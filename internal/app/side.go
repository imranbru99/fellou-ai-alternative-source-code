package app

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/page"
	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/platform"
	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/visit"
)

// ownList is a CSV list of the workspace, ready for looking up.
type ownList struct {
	head []string
	key  int
	rows map[string]map[string]string
}

func (l *ownList) find(v string) (map[string]string, bool) {
	if l == nil || v == "" {
		return nil, false
	}
	m, ok := l.rows[page.Fold(v)]
	return m, ok
}

// readOwnList reads CSV with commas, semicolons or tabs. The first line has the names of the columns.
func readOwnList(body, with string) (*ownList, error) {
	body = strings.TrimPrefix(strings.TrimSpace(body), "\ufeff")
	first, _, _ := strings.Cut(body, "\n")
	r := csv.NewReader(strings.NewReader(body))
	r.FieldsPerRecord, r.LazyQuotes, r.TrimLeadingSpace = -1, true, true
	for _, d := range []rune{';', '\t'} {
		if strings.Count(first, string(d)) > strings.Count(first, string(r.Comma)) {
			r.Comma = d
		}
	}
	rs, err := r.ReadAll()
	if err != nil || len(rs) < 2 {
		return nil, fail("The list needs a first line with the names of the columns and at least one more line.")
	}
	if len(rs) > 20001 || len(rs[0]) > 40 {
		return nil, fail("The list can have up to 20,000 lines and 40 columns.")
	}
	l := &ownList{key: -1, rows: map[string]map[string]string{}}
	for _, h := range rs[0] {
		h = strings.TrimSpace(platform.Trunc(60, h))
		if h == "" || slices.Contains(l.head, h) {
			return nil, fail("Each column in the first line needs a name of its own.")
		}
		l.head = append(l.head, h)
	}
	for i, h := range l.head {
		if with == "" && i == 0 || page.Fold(h) == page.Fold(with) {
			l.key = i
		}
	}
	if l.key < 0 {
		return nil, fail("The list has no column “%s”. It has: %s.", platform.Trunc(60, with), strings.Join(l.head, ", "))
	}
	for _, rec := range rs[1:] {
		m := map[string]string{}
		for i, v := range rec {
			if i < len(l.head) {
				m[l.head[i]] = strings.TrimSpace(v)
			}
		}
		if k := page.Fold(m[l.head[l.key]]); k != "" {
			if _, twice := l.rows[k]; !twice {
				l.rows[k] = m
			}
		}
	}
	return l, nil
}

// joinRows loads the own list of a route. It is nil when the list does not exist any more.
func (s *service) joinRows(ws int64, sp Spec) (*ownList, error) {
	if sp.Join == nil {
		return nil, nil
	}
	r, err := s.DB.One("SELECT body FROM lists WHERE id=? AND workspace_id=?", sp.Join.List, ws)
	if err != nil || r == nil {
		return nil, err
	}
	return readOwnList(r.S("body"), sp.Join.With)
}

func (s *service) resources() []*platform.Resource {
	lists := &platform.Resource{Key: "lists", Title: "Own lists", Singular: "list", Icon: "list", Limit: "lists",
		Desc: "Tables of your own, for example your articles or postcodes. A route can add their columns, keep only what is on a list, or leave it out. The whole team sees them.",
		Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "note", Label: "What it is for", Type: "text", List: true},
			{Name: "body", Label: "Lines", Type: "textarea", Required: true, Help: "CSV with commas, semicolons or tabs. The first line has the names of the columns."},
		},
		Check: func(_ *ctx, r Row) error { _, err := readOwnList(r.S("body"), ""); return err },
	}
	sites := &platform.Resource{Key: "sites", Title: "Site rules", Singular: "site rule", Icon: "globe",
		Desc: "What this workspace decided about a site. The rules of the server always apply as well: you can be more careful here, never less.",
		Fields: []platform.Field{
			{Name: "host", Label: "Site", Type: "text", Required: true, List: true, Help: "For example shop.example. It counts with and without www."},
			{Name: "pause", Label: "Pause between two requests, in seconds", Type: "number", List: true, Help: "Only longer pauses than usual have an effect. 0 keeps the usual pause."},
			{Name: "day_limit", Label: "Requests a day at most", Type: "number", List: true, Help: "0 keeps the usual limit."},
			{Name: "note", Label: "What the terms of the site say", Type: "textarea", Help: "Who checked the terms, when, and what was agreed with the site."},
			{Name: "own", Label: "Our own site", Type: "bool", Internal: true, List: true},
			{Name: "own_by", Label: "Confirmed by", Type: "text", Internal: true},
		},
		Check: func(c *ctx, r Row) error {
			u, err := s.visitor.Clean(strings.TrimSpace(r.S("host")))
			if err != nil {
				return platform.UserError("Enter the name of a site, such as shop.example.")
			}
			r["host"] = visit.Site(u)
			if r.I("pause") < 0 || r.I("pause") > 3600 || r.I("day_limit") < 0 {
				return fail("The pause can be up to 3600 seconds, and the limit cannot be negative.")
			}
			if s.DB.Int("SELECT COUNT(*) FROM sites WHERE workspace_id=? AND host=? AND id<>?", c.WSID(), r["host"], r.I("id")) > 0 {
				return fail("There is already a rule for %s.", r.S("host"))
			}
			if id := r.I("id"); id > 0 { // a confirmation belongs to one site and does not move to another
				if o, _ := s.DB.One("SELECT host FROM sites WHERE id=? AND workspace_id=?", id, c.WSID()); o != nil && o.S("host") != r.S("host") {
					r["own"], r["own_by"] = 0, ""
				}
			}
			return nil
		},
		Show: func(c *ctx, r Row) error {
			seen, _ := s.DB.All("SELECT * FROM robots_seen WHERE origin IN (?,?,?,?) ORDER BY at DESC", "https://"+r.S("host"), "http://"+r.S("host"), "https://www."+r.S("host"), "http://www."+r.S("host"))
			rts, _ := s.DB.All("SELECT r.id,r.name FROM routes r WHERE r.workspace_id=? AND r.site=? AND "+mine+" ORDER BY r.name", c.WSID(), r.S("host"), c.UID())
			return c.Render("site", Row{"Title": r.S("host"), "Rec": r, "Seen": seen, "Routes": rts, "Agent": s.visitor.UserAgent(), "Rules": s.rules(), "Write": c.Can("editor")})
		},
	}
	return []*platform.Resource{lists, sites}
}

func (s *service) blueprint(c *ctx, id string) Row {
	for _, b := range starters() {
		if b.S("id") == id {
			return b
		}
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil
	}
	b, _ := s.DB.One("SELECT * FROM blueprints WHERE id=? AND workspace_id=?", n, c.WSID())
	return b
}

// bare removes everything from a route that belongs to somebody: values, own lists, addresses and conditions with texts.
func bare(sp Spec) Spec {
	sp.Start = []string{"https://site.example/"}
	sp.Join = nil
	sp.Filter = slices.DeleteFunc(slices.Clone(sp.Filter), func(f Cond) bool { return f.Val != "" })
	if sp.Stop != nil && sp.Stop.Val != "" {
		sp.Stop = nil
	}
	sp.Cols = slices.Clone(sp.Cols)
	return sp
}

func (s *service) sideRoutes() {
	s.Member("GET /app/templates", "viewer", func(c *ctx) error {
		bs, err := s.DB.All("SELECT b.*, u.name AS who FROM blueprints b LEFT JOIN users u ON u.id=b.user_id WHERE b.workspace_id=? ORDER BY b.id DESC", c.WSID())
		if err != nil {
			return err
		}
		type card struct {
			Row
			Map  trail
			Cols []Col
		}
		cards := func(rs []Row) []card {
			out := []card{}
			for _, b := range rs {
				sp := parseSpec(b.S("spec"))
				out = append(out, card{b, sp.trail(nil, ""), sp.Cols})
			}
			return out
		}
		return c.Render("templates", Row{"Title": "Templates", "Team": cards(bs), "Built": cards(starters())})
	})
	s.Member("POST /app/routes/{id}/template", "editor", func(c *ctx) error {
		_, sp, err := s.editable(c)
		if err != nil {
			return err
		}
		if len(sp.Cols) == 0 {
			return fail("This route has no steps yet.")
		}
		name := platform.Trunc(80, c.F("name"))
		if name == "" {
			return fail("Give the template a name.")
		}
		if _, err := s.DB.Insert("blueprints", Row{"workspace_id": c.WSID(), "user_id": c.UID(), "name": name, "about": platform.Trunc(400, c.F("about")), "spec": bare(sp).text(), "created_at": platform.Now()}); err != nil {
			return err
		}
		c.Audit("template.create", name)
		return c.Go("/app/templates", "The team can use this template now. It holds the steps and the names of the columns. Addresses, values, conditions with texts and own lists were left out.")
	})
	s.Member("POST /app/templates/{id}/delete", "editor", func(c *ctx) error {
		b, err := s.Record("blueprints", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		if b.I("user_id") != c.UID() && !c.Can("manager") {
			return fail("Only the person who shared the template or a manager can delete it.")
		}
		if _, err := s.DB.Run("DELETE FROM blueprints WHERE id=?", b.I("id")); err != nil {
			return err
		}
		return c.Go("/app/templates", "Deleted.")
	})
	s.Member("POST /app/sites/{id}/own", "owner", func(c *ctx) error {
		r, err := s.Record("sites", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		to := "/app/sites/" + r.S("id")
		if c.F("do") == "remove" {
			_, err := s.DB.Run("UPDATE sites SET own=0, own_by='' WHERE id=?", r.I("id"))
			c.Audit("site.robots", r.S("host")+": robots.txt applies again")
			return either(err, c.Go(to, "robots.txt applies again."))
		}
		if !strings.EqualFold(strings.TrimSpace(c.F("host")), r.S("host")) {
			return fail("Type the name of the site to confirm that it is yours.")
		}
		by := c.User.S("name") + ", " + time.Now().UTC().Format("2 January 2006")
		if _, err := s.DB.Run("UPDATE sites SET own=1, own_by=? WHERE id=?", by, r.I("id")); err != nil {
			return err
		}
		c.Audit("site.robots", r.S("host")+": confirmed as own site, robots.txt is not applied")
		return c.Go(to, "Confirmed. For this workspace, robots.txt of "+r.S("host")+" is not applied. Every page collected that way says so.")
	})
	s.Staff("GET /admin/visits", "admin", func(c *ctx) error {
		hs, err := s.DB.All("SELECT * FROM hosts ORDER BY last_at DESC LIMIT 100")
		if err != nil {
			return err
		}
		return c.Render("admin_visits", Row{"Title": "Visiting rules", "Rules": s.rules(), "Pause": strconv.FormatFloat(s.rules().Pause.Seconds(), 'f', -1, 64), "Agent": s.visitor.UserAgent(), "Hosts": hs, "Blocked": strings.Join(s.rules().Blocked, "\n"), "Today": time.Now().UTC().Format("2006-01-02"), "Now": time.Now().UnixMilli()})
	})
	s.Staff("POST /admin/visits", "admin", func(c *ctx) error {
		pause, err := strconv.ParseFloat(c.F("pause"), 64)
		day, err2 := strconv.ParseInt(c.F("day"), 10, 64)
		if err != nil || err2 != nil || pause < 1 || pause > 600 || day < 1 || day > 100000 {
			return fail("The pause is between 1 and 600 seconds, and the daily limit between 1 and 100000 requests.")
		}
		contact := platform.Trunc(200, c.F("contact"))
		if contact != "" && !strings.HasPrefix(contact, "https://") && !strings.HasPrefix(contact, "http://") && !strings.Contains(contact, "@") {
			return fail("The contact is a web address or an e-mail address.")
		}
		blocked := []string{}
		for _, l := range strings.Fields(c.F("blocked")) {
			u, err := s.visitor.Clean(l)
			if err != nil {
				return fail("“%s” is not the name of a site.", platform.Trunc(60, l))
			}
			if h := visit.Site(u); !slices.Contains(blocked, h) {
				blocked = append(blocked, h)
			}
		}
		for k, v := range map[string]string{"visit_contact": contact, "visit_pause": strconv.FormatFloat(pause, 'f', -1, 64), "visit_day": strconv.FormatInt(day, 10), "visit_blocked": strings.Join(blocked, " ")} {
			if err := s.SetSetting(k, v); err != nil {
				return err
			}
		}
		c.Audit("admin.visits", fmt.Sprintf("pause %v s, %d a day, %d sites blocked", pause, day, len(blocked)))
		return c.Go("/admin/visits", "Saved. This applies to every workspace.")
	})
	s.Public("GET /bot", func(c *ctx) error {
		r := s.rules()
		return c.Render("bot", Row{"Title": "For site owners", "Agent": s.visitor.UserAgent(), "Rules": r, "Pause": strconv.FormatFloat(r.Pause.Seconds(), 'f', -1, 64), "Link": strings.HasPrefix(r.Contact, "http")})
	})
	s.Mux.HandleFunc("GET /practice/{host}/", func(w http.ResponseWriter, q *http.Request) {
		h := s.visitor.Practice[q.PathValue("host")]
		if h == nil {
			http.NotFound(w, q)
			return
		}
		u := *q.URL
		u.Path = strings.TrimPrefix(u.Path, "/practice/"+q.PathValue("host"))
		x := q.Clone(q.Context())
		x.URL = &u
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'; sandbox allow-top-navigation-by-user-activation")
		w.Header().Set("X-Robots-Tag", "noindex")
		h.ServeHTTP(&prefixed{ResponseWriter: w, host: q.PathValue("host")}, x)
	})
	for p, min := range map[string]string{"GET /api/v1/routes": "viewer", "GET /api/v1/routes/{id}": "viewer"} {
		one := strings.Contains(p, "{id}")
		s.API(p, min, func(c *ctx) error {
			show := func(r Row) Row {
				sp, cols := parseSpec(r.S("spec")), []string{}
				for _, x := range sp.Cols {
					cols = append(cols, x.Name)
				}
				return Row{"id": r.I("id"), "name": r.S("name"), "site": r.S("site"), "state": r.S("state"), "trouble": r.S("trouble"), "columns": cols, "every": r.S("every"), "next_at": iso(r.I("next_at")), "accepted_run": r.I("accepted_run")}
			}
			if one {
				r, err := s.route(c, c.ID("id"))
				if err != nil {
					return err
				}
				return c.JSON(200, show(r))
			}
			rs, err := s.DB.All("SELECT r.* FROM routes r WHERE r.workspace_id=? AND "+mine+" ORDER BY r.id", c.WSID(), c.UID())
			if err != nil {
				return err
			}
			out := []Row{}
			for _, r := range rs {
				out = append(out, show(r))
			}
			return c.JSON(200, Row{"routes": out})
		})
	}
	s.API("GET /api/v1/routes/{id}/table", "viewer", func(c *ctx) error {
		r, err := s.route(c, c.ID("id"))
		if err != nil {
			return err
		}
		run, err := s.DB.One("SELECT * FROM runs WHERE id=? AND review='accepted'", r.I("accepted_run"))
		if err != nil {
			return err
		}
		if run == nil {
			return fail("No table of this route was accepted yet.")
		}
		t, err := s.table(run)
		if err != nil {
			return err
		}
		return c.JSON(200, Row{"route": Row{"id": r.I("id"), "name": r.S("name")}, "run": runInfo(run), "columns": t.Head, "entries": t.json(c.F("evidence") == "1")})
	})
	s.API("POST /api/v1/routes/{id}/run", "editor", func(c *ctx) error {
		r, err := s.route(c, c.ID("id"))
		if err != nil {
			return err
		}
		id, err := s.start(r, c.UID(), "api")
		if err != nil {
			return err
		}
		return c.JSON(202, Row{"id": id, "state": "running"})
	})
	s.API("GET /api/v1/runs/{id}", "viewer", func(c *ctx) error {
		run, _, err := s.run(c, c.ID("id"))
		if err != nil {
			return err
		}
		return c.JSON(200, runInfo(run))
	})
}

func practicePath(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	p := "/practice/" + u.Hostname() + u.EscapedPath()
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	return p
}

func (s *service) dashboard(c *ctx) (string, Row, error) {
	ws, uid := c.WSID(), c.UID()
	routes, err := s.DB.All("SELECT r.* FROM routes r WHERE r.workspace_id=? AND "+mine+" ORDER BY r.updated_at DESC LIMIT 50", ws, uid)
	if err != nil {
		return "", nil, err
	}
	review, err := s.DB.All(runCounts+"WHERE n.workspace_id=? AND "+mine+" AND n.review='open' AND n.state='done' AND n.id>r.accepted_run ORDER BY n.id DESC LIMIT 6", ws, uid)
	if err != nil {
		return "", nil, err
	}
	active, err := s.DB.All(runCounts+"WHERE n.workspace_id=? AND "+mine+" AND n.state IN ('running','waiting','paused') ORDER BY n.id DESC LIMIT 6", ws, uid)
	if err != nil {
		return "", nil, err
	}
	trouble, plans := []Row{}, []Row{}
	for _, r := range routes {
		if r.S("trouble") != "" {
			trouble = append(trouble, r)
		}
		if r.I("next_at") > 0 {
			plans = append(plans, r)
		}
	}
	slices.SortFunc(plans, func(a, b Row) int { return int(a.I("next_at") - b.I("next_at")) })
	// the newest accepted tables with what moved
	news, err := s.DB.All(runCounts+"WHERE n.workspace_id=? AND "+mine+" AND n.id=r.accepted_run ORDER BY n.reviewed_at DESC, n.id DESC LIMIT 5", ws, uid)
	if err != nil {
		return "", nil, err
	}
	lim := c.Plan().Limits["pages"]
	d := Row{"Title": "Overview", "Routes": len(routes), "Review": review, "Active": active, "Trouble": trouble, "Plans": plans, "News": news, "Used": s.Used(ws, "pages"), "Limit": lim, "Contact": s.rules().Contact != ""}
	return "overview", d, nil
}

func (s *service) starter(ws, owner int64) error {
	_, err := s.DB.Insert("lists", Row{"workspace_id": ws, "created_by": owner, "name": "Example: our beds", "note": "Goes with the practice shop. Delete it when you like.", "body": "Name,Bed\nBlack kale,North 1\nWinter leek,North 2\nSugar pea,South 4", "created_at": platform.Now()})
	return err
}
