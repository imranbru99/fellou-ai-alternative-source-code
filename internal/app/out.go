package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/agent"
	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/platform"
)

var plainNumber = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

// safe stops spreadsheet programs from running the text of a cell as a formula.
func safe(s string) string {
	t := strings.TrimLeft(s, " \t\r\n")
	if t != "" && strings.ContainsRune("=+-@|%", rune(t[0])) && !plainNumber.MatchString(s) || s != t && strings.ContainsAny(s[:1], "\t\r") {
		return "'" + s
	}
	return s
}

// table is a run in the form in which it leaves the program.
type table struct {
	Head []string
	IDs  []string
	Rows []Row
	Page map[int64]Row
}

func (s *service) table(run Row) (table, error) {
	sp := parseSpec(run.S("spec"))
	t := table{Page: map[int64]Row{}}
	for _, c := range sp.Cols {
		t.Head, t.IDs = append(t.Head, c.Name), append(t.IDs, c.ID)
	}
	if sp.Join != nil {
		for i, a := range sp.Join.Add {
			t.Head, t.IDs = append(t.Head, a), append(t.IDs, fmt.Sprintf("j%d", i))
		}
	}
	ps, err := s.DB.All("SELECT id,kind,CASE final WHEN '' THEN url ELSE final END AS url,at,copy_id FROM run_pages WHERE run_id=?", run.I("id"))
	if err != nil {
		return t, err
	}
	for _, p := range ps {
		t.Page[p.I("id")] = p
	}
	t.Rows, err = s.DB.All("SELECT * FROM run_rows WHERE run_id=? AND state='keep' ORDER BY id", run.I("id"))
	return t, err
}

func iso(n int64) string {
	if n == 0 {
		return ""
	}
	return time.Unix(n, 0).UTC().Format(time.RFC3339)
}

func (t table) csv(w http.ResponseWriter, name string) error {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.csv"`)
	_, _ = w.Write([]byte("\ufeff"))
	c := csv.NewWriter(w)
	c.UseCRLF = true
	head := []string{}
	for _, h := range append(append([]string{}, t.Head...), "Page", "Collected at") {
		head = append(head, safe(h))
	}
	_ = c.Write(head)
	for _, r := range t.Rows {
		cells, rec := parseCells(r.S("cells")), []string{}
		for _, id := range t.IDs {
			rec = append(rec, safe(cells[id].V))
		}
		p := t.Page[r.I("page_id")]
		if i := t.Page[r.I("inner_id")]; i != nil && i.I("copy_id") > 0 {
			p = i
		}
		_ = c.Write(append(rec, safe(p.S("url")), iso(p.I("at"))))
	}
	c.Flush()
	return c.Error()
}

// json lists the entries. Each value can bring its evidence along.
func (t table) json(evidence bool) []Row {
	out := []Row{}
	for _, r := range t.Rows {
		cells, vals, ev := parseCells(r.S("cells")), map[string]string{}, map[string]Row{}
		for i, id := range t.IDs {
			c := cells[id]
			vals[t.Head[i]] = c.V
			if evidence && c.At != "" {
				p := t.Page[c.P]
				e := Row{"place": c.At, "page": p.S("url"), "read_at": iso(p.I("at"))}
				if c.Raw != "" {
					e["text"] = c.Raw
				}
				if c.Ask != "" {
					e["check"] = c.Ask
				}
				ev[t.Head[i]] = e
			}
		}
		x := Row{"values": vals}
		if d := r.S("diff"); d != "" {
			x["compared"] = d
		}
		if evidence {
			x["evidence"] = ev
		}
		out = append(out, x)
	}
	return out
}

func runInfo(run Row) Row {
	x := Row{"id": run.I("id"), "state": run.S("state"), "review": run.S("review"), "message": run.S("message"), "started_at": iso(run.I("created_at")), "ended_at": iso(run.I("ended_at")), "new": run.I("n_new"), "changed": run.I("n_changed"), "same": run.I("n_same")}
	if run.I("n_gone") >= 0 {
		x["gone"] = run.I("n_gone")
	}
	return x
}

func (s *service) outRoutes() {
	export := func(c *ctx, run, r Row, kind string) error {
		if run.S("review") == "" {
			return fail("This run has no table yet.")
		}
		t, err := s.table(run)
		if err != nil {
			return err
		}
		if kind == "csv" {
			return t.csv(c.W, platform.Slug(r.S("name"))+"-"+run.S("id"))
		}
		return c.JSON(200, Row{"route": Row{"id": r.I("id"), "name": r.S("name")}, "run": runInfo(run), "columns": t.Head, "entries": t.json(c.F("evidence") == "1")})
	}
	for _, kind := range []string{"csv", "json"} {
		s.Member("GET /app/walks/{id}/table."+kind, "viewer", func(c *ctx) error {
			run, r, err := s.run(c, c.ID("id"))
			if err != nil {
				return err
			}
			return export(c, run, r, kind)
		})
	}
	// an address with a key, for programs that cannot send a header. It only shows the table that counts.
	s.Mux.HandleFunc("GET /out/{key}", func(w http.ResponseWriter, q *http.Request) {
		c := &ctx{W: w, R: q, App: s.App}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex")
		key, kind, _ := strings.Cut(q.PathValue("key"), ".")
		if !s.Allow("out:"+c.IP(), 120, time.Minute) {
			_ = c.JSON(429, Row{"error": "too many requests"})
			return
		}
		var r Row
		if len(key) == 40 && (kind == "csv" || kind == "json") {
			r, _ = s.DB.One("SELECT r.* FROM routes r JOIN workspaces w ON w.id=r.workspace_id AND w.status='active' JOIN members m ON m.workspace_id=r.workspace_id AND m.user_id=r.user_id JOIN users u ON u.id=r.user_id AND u.status='active' WHERE r.out_hash=?", platform.Hash(key))
		}
		if r == nil {
			_ = c.JSON(404, Row{"error": "not found"})
			return
		}
		run, _ := s.DB.One("SELECT * FROM runs WHERE id=? AND review='accepted'", r.I("accepted_run"))
		if run == nil {
			_ = c.JSON(404, Row{"error": "no table was accepted yet"})
			return
		}
		if err := export(c, run, r, kind); err != nil {
			_ = c.JSON(500, Row{"error": "internal error"})
		}
	})
	s.Member("POST /app/routes/{id}/out", "editor", func(c *ctx) error {
		r, err := s.route(c, c.ID("id"))
		if err != nil {
			return err
		}
		if c.F("do") == "remove" {
			_, err := s.DB.Run("UPDATE routes SET out_hash='', out_start='' WHERE id=?", r.I("id"))
			c.Audit("route.address", r.S("name")+": removed")
			return either(err, c.Go("/app/routes/"+r.S("id")+"/use", "The address does not work any more."))
		}
		key := platform.Token(20)
		if _, err := s.DB.Run("UPDATE routes SET out_hash=?, out_start=? WHERE id=?", platform.Hash(key), key[:6], r.I("id")); err != nil {
			return err
		}
		c.Audit("route.address", r.S("name")+": new")
		return s.usePage(c, r.I("id"), Row{"NewOut": s.Cfg.BaseURL + "/out/" + key})
	})
	s.Member("POST /app/routes/{id}/hook", "editor", func(c *ctx) error {
		r, err := s.route(c, c.ID("id"))
		if err != nil {
			return err
		}
		to := "/app/routes/" + r.S("id") + "/use"
		if c.F("do") == "remove" {
			_, err := s.DB.Run("UPDATE routes SET hook_url='', hook_key='' WHERE id=?", r.I("id"))
			_, _ = s.DB.Run("UPDATE deliveries SET state='failed', note='The address was removed.' WHERE route_id=? AND state='queued'", r.I("id"))
			return either(err, c.Go(to, "Nothing is sent any more."))
		}
		u := c.F("hook")
		if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") || len(u) > 1000 {
			return fail("Enter a full address that starts with https://.")
		}
		key := platform.Token(24)
		if _, err := s.DB.Run("UPDATE routes SET hook_url=?, hook_key=? WHERE id=?", s.Seal(u), s.Seal(key), r.I("id")); err != nil {
			return err
		}
		c.Audit("route.hook", r.S("name")+": new address")
		return s.usePage(c, r.I("id"), Row{"NewKey": key})
	})
}

// either returns the first error that is there.
func either(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// Signature signs a request body together with its time.
func Signature(key, stamp string, body []byte) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(stamp + "."))
	m.Write(body)
	return "v1=" + hex.EncodeToString(m.Sum(nil))
}

// deliver sends accepted tables to the addresses of their routes.
func (s *service) deliver(c context.Context) {
	rs, _ := s.DB.All("SELECT * FROM deliveries WHERE state='queued' AND next_at<=? ORDER BY id LIMIT 20", platform.Now())
	for _, d := range rs {
		if c.Err() != nil {
			return
		}
		if n, err := s.DB.Changed("UPDATE deliveries SET state='sending', tries=tries+1 WHERE id=? AND state='queued'", d.I("id")); err != nil || n == 0 {
			continue
		}
		guard("deliver", func() { s.send(c, d) }, nil)
	}
}

func (s *service) send(c context.Context, d Row) {
	state, note, wait := "failed", "", time.Duration(0)
	defer func() {
		if c.Err() != nil && state != "sent" {
			return // the next start sends it
		}
		_, _ = s.DB.Run("UPDATE deliveries SET state=?, note=?, next_at=? WHERE id=?", state, note, time.Now().Add(wait).Unix(), d.I("id"))
	}()
	r, _ := s.DB.One("SELECT * FROM routes WHERE id=?", d.I("route_id"))
	run, _ := s.DB.One("SELECT * FROM runs WHERE id=?", d.I("run_id"))
	if r == nil || run == nil || r.S("hook_url") == "" {
		note = "The address or the table does not exist any more."
		return
	}
	t, err := s.table(run)
	if err != nil {
		note = "The table could not be read."
		return
	}
	body, _ := json.Marshal(Row{"id": d.I("id"), "event": "table.accepted", "route": Row{"id": r.I("id"), "name": r.S("name")}, "run": runInfo(run), "columns": t.Head, "entries": t.json(false)})
	x, stop := context.WithTimeout(c, 20*time.Second)
	defer stop()
	rq, err := http.NewRequestWithContext(x, "POST", s.Open(r.S("hook_url")), bytes.NewReader(body))
	if err != nil {
		note = "The address is not valid."
		return
	}
	stamp := strconv.FormatInt(platform.Now(), 10)
	rq.Header.Set("Content-Type", "application/json")
	rq.Header.Set("User-Agent", "Wayleave/1.0")
	rq.Header.Set("X-Wayleave-Id", d.S("id"))
	rq.Header.Set("X-Wayleave-Time", stamp)
	rq.Header.Set("X-Wayleave-Signature", Signature(s.Open(r.S("hook_key")), stamp, body))
	cl := agent.Client(s.Cfg.AllowPrivateNet, 20*time.Second)
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	rs, err := cl.Do(rq)
	retry := func(text string) {
		note = text
		if d.I("tries") < 5 {
			state, wait = "queued", 30*time.Second<<(2*d.I("tries"))
		}
	}
	if err != nil {
		if strings.Contains(err.Error(), "private and local") {
			note = "Private and local addresses are blocked on this server."
			return
		}
		retry("The receiver could not be reached.")
		return
	}
	rs.Body.Close()
	switch {
	case rs.StatusCode/100 == 2:
		state, note = "sent", ""
	case rs.StatusCode == 408 || rs.StatusCode == 429 || rs.StatusCode >= 500:
		retry(fmt.Sprintf("The receiver answered with error %d.", rs.StatusCode))
	default:
		note = fmt.Sprintf("The receiver did not accept the table (error %d).", rs.StatusCode)
	}
}
