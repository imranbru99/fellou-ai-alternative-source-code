package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/page"
	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/platform"
	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/visit"
)

// option is one way to read what a person pointed at.
type option struct {
	From     string   `json:"from"`
	Rule     string   `json:"rule"`
	Entries  string   `json:"entries,omitempty"`
	Take     string   `json:"take"`
	Kind     string   `json:"kind"`
	After    string   `json:"after,omitempty"`
	Before   string   `json:"before,omitempty"`
	Format   string   `json:"format,omitempty"`
	Order    string   `json:"order,omitempty"`
	Name     string   `json:"name"`
	Count    int      `json:"count"`
	Of       int      `json:"of"`
	Seen     int      `json:"seen"`
	Samples  []sample `json:"samples"`
	Marks    []int    `json:"marks"`
	Personal string   `json:"personal,omitempty"`
}

type sample struct {
	Raw string `json:"raw"`
	V   string `json:"v"`
	Ask string `json:"ask,omitempty"`
}

func (o option) col() Col {
	return Col{Name: o.Name, From: o.From, Rule: o.Rule, Take: o.Take, Kind: o.Kind, After: o.After, Before: o.Before, Format: o.Format, Order: o.Order, Personal: o.Personal, Seen: o.Seen}
}

// measure reads a column on the copies at hand. docs are pages of the same kind.
func measure(o *option, entries string, docs []*page.Doc) error {
	var r *page.Rule
	if o.Rule != "" || o.From != "entry" {
		var err error
		if r, err = page.ParseRule(o.Rule); err != nil {
			return fail("This rule cannot be used: %s.", err)
		}
	}
	c := o.col()
	o.Count, o.Of, o.Samples, o.Marks, o.Personal = 0, 0, []sample{}, []int{}, ""
	for i, d := range docs {
		scopes := []*html.Node{nil}
		if o.From == "entry" {
			if scopes = d.Find(rule(entries), nil, maxRows); len(scopes) == 0 {
				continue
			}
		}
		for _, sc := range scopes {
			o.Of++
			cell := c.read(d, r, sc)
			if cell == (Cell{}) {
				continue
			}
			o.Count++
			if i == 0 {
				o.Marks = append(o.Marks, cell.N)
			}
			raw := cell.Raw
			if raw == "" {
				raw = cell.V
			}
			if o.Personal == "" {
				o.Personal = page.Personal(o.Name, raw)
			}
			if len(o.Samples) < 8 {
				o.Samples = append(o.Samples, sample{platform.Trunc(160, raw), platform.Trunc(160, cell.V), cell.Ask})
			}
		}
	}
	if o.Of > 0 {
		o.Seen = o.Count * 100 / o.Of
		if o.Count > 0 {
			o.Seen = max(o.Seen, 1)
		}
	}
	return nil
}

// dress fills in what can be guessed about a new column.
func dress(o *option, sp Spec, entries string, docs []*page.Doc, n *html.Node) error {
	d := docs[0]
	o.Take, o.Kind = "text", "text"
	if n.Data == "img" {
		o.Take = "image"
	}
	o.Name = d.Name(n, rule(o.Rule), o.After)
	if err := measure(o, entries, docs); err != nil {
		return err
	}
	if o.Take == "text" {
		raw := []string{}
		for _, s := range o.Samples {
			raw = append(raw, page.Tidy(s.Raw, o.After, ""))
		}
		if o.Kind = page.Kind(raw, d.Lang); o.Kind != "text" {
			_ = measure(o, entries, docs)
		}
	}
	if o.Name == "" {
		o.Name = map[string]string{"number": "Number", "date": "Date"}[o.Kind]
	}
	if o.Name == "" {
		o.Name = "Value"
	}
	base := o.Name
	for i := 2; slices.ContainsFunc(sp.Cols, func(c Col) bool { return page.Fold(c.Name) == page.Fold(o.Name) }); i++ {
		o.Name = fmt.Sprintf("%s %d", base, i)
	}
	return nil
}

// suggest turns examples into rules. inner says that the examples stand on the page of an entry.
func suggest(sp Spec, inner bool, docs []*page.Doc, nodes []*html.Node, mode string) ([]option, error) {
	d, last := docs[0], nodes[len(nodes)-1]
	out := []option{}
	rows := []*html.Node{}
	if sp.Entries != "" && !inner {
		rows = d.Find(rule(sp.Entries), nil, maxRows)
	}
	switch mode {
	case "next":
		g := d.NextLink(last)
		if inner || g == nil || g.Rule == nil {
			return nil, fail("There is no link here. Click the link that leads to the next page of the list.")
		}
		to := d.Take(g.Nodes[0], "link")
		return []option{{From: "page", Rule: g.Rule.String(), Take: "link", Kind: "text", Name: "Next page", Count: 1, Of: 1, Marks: []int{d.Number(last)}, Samples: []sample{{to, to, ""}}}}, nil
	case "follow":
		row := page.Row(rows, last)
		if row == nil {
			return nil, fail("Click a link inside one of the entries.")
		}
		o := option{From: "entry", Take: "link", Kind: "text", Name: "Page of the entry"}
		for x := last; x != nil && x != row.Parent; x = x.Parent { // the link around or inside the place
			if d.Take(x, "link") == "" {
				continue
			}
			for _, p := range d.Inside(rows, row, x) {
				o.Rule = p.Rule.String()
				if err := measure(&o, sp.Entries, docs); err != nil {
					return nil, err
				}
				out = append(out, o)
			}
			break
		}
		if len(out) == 0 {
			return nil, fail("There is no link at this place.")
		}
		return out[:1], nil
	}
	if inner || sp.Entries == "" && len(sp.Cols) > 0 {
		from := "page"
		if inner {
			from = "inner"
		}
		for _, p := range d.Inside([]*html.Node{nil}, nil, last) {
			o := option{From: from, Rule: p.Rule.String(), After: p.After}
			if err := dress(&o, sp, "", docs, last); err != nil {
				return nil, err
			}
			out = append(out, o)
		}
		slices.SortStableFunc(out, func(a, b option) int { return b.Count - a.Count })
		return out, nil
	}
	if len(rows) > 0 {
		if row := page.Row(rows, last); row != nil {
			for _, p := range d.Inside(rows, row, last) {
				o := option{From: "entry", Rule: p.Rule.String(), After: p.After}
				if err := dress(&o, sp, sp.Entries, docs, last); err != nil {
					return nil, err
				}
				out = append(out, o)
			}
			return out, nil
		}
		for _, p := range d.Inside([]*html.Node{nil}, nil, last) { // for example a heading above the list
			o := option{From: "page", Rule: p.Rule.String(), After: p.After}
			if err := dress(&o, sp, "", docs, last); err != nil {
				return nil, err
			}
			out = append(out, o)
		}
		return out, nil
	}
	// the first example of a route: what is an entry?
	for _, g := range d.Similar(nodes) {
		if len(g.Nodes) < 2 {
			continue
		}
		e := d.Entries(g.Nodes)
		if e == nil {
			continue
		}
		row := page.Row(e.Nodes, last)
		if row == nil {
			continue
		}
		for _, p := range d.Inside(e.Nodes, row, last) {
			o := option{From: "entry", Rule: p.Rule.String(), Entries: e.Rule.String(), After: p.After}
			if err := dress(&o, sp, o.Entries, docs, last); err != nil {
				return nil, err
			}
			out = append(out, o)
			break
		}
	}
	if len(nodes) == 1 {
		for _, p := range d.Inside([]*html.Node{nil}, nil, last) {
			o := option{From: "page", Rule: p.Rule.String(), After: p.After}
			if err := dress(&o, sp, "", docs, last); err != nil {
				return nil, err
			}
			out = append(out, o)
			break
		}
	}
	if len(out) == 0 {
		return nil, fail("These examples have nothing in common that a rule could use. Point at two values of the same kind, for example two names.")
	}
	return out, nil
}

// drawing loads the page copies on which a route is drawn.
func (s *service) drawing(r Row) (list Row, inner []Row, err error) {
	rs, err := s.DB.All("SELECT id,kind,url,title,size,skipped,at FROM copies WHERE route_id=? AND drawing=1 ORDER BY id", r.I("id"))
	if err != nil {
		return nil, nil, err
	}
	inner = []Row{}
	for _, c := range rs {
		if c.S("kind") == "list" {
			list = c
		} else {
			inner = append(inner, c)
		}
	}
	return list, inner, nil
}

func (s *service) open(id int64) (*page.Doc, error) {
	c, err := s.DB.One("SELECT url,body FROM copies WHERE id=?", id)
	if err != nil || c == nil {
		return nil, either(err, platform.ErrNotFound)
	}
	s.reading <- struct{}{}
	defer func() { <-s.reading }()
	d, err := page.Parse(unpack(c.S("body")), c.S("url"))
	if err != nil {
		return nil, fail("This page is not readable HTML.")
	}
	return d, nil
}

func (s *service) openAll(cs []Row) []*page.Doc {
	out := []*page.Doc{}
	for _, c := range cs {
		if d, err := s.open(c.I("id")); err == nil {
			out = append(out, d)
		}
	}
	return out
}

// fetch gets one page while a person is waiting.
func (s *service) fetch(c *ctx, address string) (*visit.Page, *page.Doc, string, error) {
	if _, err := s.visitor.Clean(address); err != nil {
		return nil, nil, "", platform.UserError(err.Error())
	}
	if !s.Allow(fmt.Sprintf("fetch:%d", c.UID()), 30, 10*time.Minute) {
		return nil, nil, "", fail("You opened many pages in a short time. Wait a few minutes.")
	}
	if err := s.Spend(c.WSID(), "pages", 1); err != nil {
		return nil, nil, "", err
	}
	x, stop := context.WithTimeout(c.R.Context(), 50*time.Second)
	defer stop()
	pg, err := s.visitor.Get(x, s.ask(c.WSID(), address))
	if err != nil {
		var p *visit.Problem
		if errors.As(err, &p) {
			t := p.Text
			if !p.Until.IsZero() {
				t += " Try again after " + p.Until.UTC().Format("15:04") + " UTC."
			}
			return nil, nil, "", platform.UserError(t)
		}
		if x.Err() != nil {
			return nil, nil, "", fail("This took too long. The site is slow, or other routes are using it.")
		}
		return nil, nil, "", err
	}
	d, text, err := s.parse(pg)
	if err != nil {
		return nil, nil, "", fail("This page is not readable HTML.")
	}
	return pg, d, text, nil
}

func (s *service) keepCopy(x *sql.Tx, ws, route int64, kind string, pg *visit.Page, d *page.Doc, text string) (int64, error) {
	q, err := x.Exec("INSERT INTO copies(workspace_id,route_id,kind,url,title,body,size,skipped,drawing,at) VALUES(?,?,?,?,?,?,?,?,1,?)", ws, route, kind, pg.Final, d.Title, pack([]byte(text)), len(text), pg.Skipped, pg.At.Unix())
	if err != nil {
		return 0, err
	}
	return q.LastInsertId()
}

// change stores a new version of a route. It has to be confirmed again before it can run.
func (s *service) change(c *ctx, r Row, sp Spec) error {
	if err := sp.check(); err != nil {
		return err
	}
	n, err := s.DB.Changed("UPDATE routes SET spec=?, rev=rev+1, state='draft', site=?, updated_at=? WHERE id=? AND rev=?", sp.text(), siteOf(sp.Start[0]), platform.Now(), r.I("id"), r.I("rev"))
	if err == nil && n == 0 {
		err = fail("Somebody else changed this route at the same moment. Look at it and try again.")
	}
	return err
}

func (s *service) editable(c *ctx) (Row, Spec, error) {
	r, err := s.route(c, c.ID("id"))
	if err != nil {
		return nil, Spec{}, err
	}
	return r, parseSpec(r.S("spec")), nil
}

func (s *service) drawRoutes() {
	draw := func(r Row) string { return "/app/routes/" + r.S("id") + "/draw" }
	s.Member("GET /app/draw", "editor", func(c *ctx) error {
		bs, _ := s.DB.All("SELECT * FROM blueprints WHERE workspace_id=? ORDER BY id DESC", c.WSID())
		var from Row
		if id := c.F("template"); id != "" {
			from = s.blueprint(c, id)
		}
		return c.Render("draw_new", Row{"Title": "Draw a route", "Templates": append(bs, starters()...), "From": from, "Practice": practiceList(), "Contact": s.rules().Contact, "Address": c.F("address")})
	})
	s.Member("POST /app/routes", "editor", func(c *ctx) error {
		if c.F("terms") != "1" {
			return fail("Confirm that you may collect from this site. Its terms, copyright and the protection of personal data are your responsibility.")
		}
		lim, ok := s.PlanOf(c.WS).Limits["routes"]
		if ok && lim >= 0 && s.DB.Int("SELECT COUNT(*) FROM routes WHERE workspace_id=?", c.WSID()) >= lim {
			return fail("Your plan includes %d routes. Upgrade to add more.", lim)
		}
		pg, d, text, err := s.fetch(c, c.F("address"))
		if err != nil {
			return err
		}
		sp := Spec{Start: []string{pg.Final}, Pages: 5, Max: 500, Cols: []Col{}}
		if u, err := s.visitor.Clean(c.F("address")); err == nil {
			sp.Start[0] = u.String()
		}
		if b := s.blueprint(c, c.F("template")); b != nil {
			sp = parseSpec(b.S("spec"))
			u, _ := s.visitor.Clean(c.F("address"))
			sp.Start = []string{u.String()}
			got := sp.readList(d)
			for i := range sp.Cols {
				o := option{From: sp.Cols[i].From, Rule: sp.Cols[i].Rule, Take: sp.Cols[i].Take, Kind: sp.Cols[i].Kind, Name: sp.Cols[i].Name}
				if o.From != "inner" && measure(&o, sp.Entries, []*page.Doc{d}) == nil {
					sp.Cols[i].Seen, sp.Cols[i].Personal = o.Seen, o.Personal
				}
			}
			_ = got
		}
		name := platform.Trunc(80, c.F("name"))
		if name == "" {
			name = platform.Trunc(80, d.Title)
		}
		if name == "" {
			name = siteOf(pg.Final)
		}
		if err := sp.check(); err != nil {
			return err
		}
		now, id := platform.Now(), int64(0)
		err = s.tx(func(x *sql.Tx) error {
			q, err := x.Exec("INSERT INTO routes(workspace_id,user_id,private,name,site,spec,terms_by,terms_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)", c.WSID(), c.UID(), c.F("private") == "1", name, siteOf(sp.Start[0]), sp.text(), c.User.S("name"), now, now, now)
			if err != nil {
				return err
			}
			id, _ = q.LastInsertId()
			_, err = s.keepCopy(x, c.WSID(), id, "list", pg, d, text)
			return err
		})
		if err != nil {
			return err
		}
		c.Audit("route.create", siteOf(sp.Start[0])+", terms confirmed")
		to := fmt.Sprintf("/app/routes/%d/draw", id)
		if sp.Follow != "" {
			r, err := s.route(c, id)
			if err == nil {
				if err = s.sampleInner(c, r, sp); err != nil {
					return c.Fail(to, err.Error())
				}
			}
		}
		if d.NeedsScript() {
			return c.Fail(to, "This page builds itself with JavaScript. What the site sends without it is almost empty, so there is probably nothing to collect here.")
		}
		return c.Go(to, "")
	})
	s.Member("GET /app/routes/{id}/draw", "editor", func(c *ctx) error {
		r, sp, err := s.editable(c)
		if err != nil {
			return err
		}
		data, err := s.drawPage(c, r, sp)
		if err != nil {
			return err
		}
		return c.Render("draw", data)
	})
	s.Member("GET /app/copies/{id}", "viewer", s.showCopy)
	s.Member("POST /app/routes/{id}/point", "editor", s.point)
	s.Member("POST /app/routes/{id}/columns", "editor", func(c *ctx) error {
		r, sp, err := s.editable(c)
		if err != nil {
			return err
		}
		if err := s.addColumn(c, r, sp); err != nil {
			return err
		}
		return c.Go(draw(r)+"?on="+onOf(c.F("from")), "")
	})
	s.Member("POST /app/routes/{id}/columns/{col}/{do}", "editor", func(c *ctx) error {
		r, sp, err := s.editable(c)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(sp.Cols, func(x Col) bool { return x.ID == c.R.PathValue("col") })
		if i < 0 {
			return platform.ErrNotFound
		}
		id := sp.Cols[i].ID
		switch c.R.PathValue("do") {
		case "delete":
			sp.Cols = slices.Delete(sp.Cols, i, i+1)
			sp.Filter = slices.DeleteFunc(sp.Filter, func(f Cond) bool { return f.Col == id })
			if sp.Stop != nil && sp.Stop.Col == id {
				sp.Stop = nil
			}
			if sp.Join != nil && sp.Join.Col == id {
				sp.Join = nil
			}
			if len(sp.Cols) == 0 {
				sp.Entries, sp.Next, sp.Follow = "", "", ""
			}
		case "left":
			if i > 0 {
				sp.Cols[i], sp.Cols[i-1] = sp.Cols[i-1], sp.Cols[i]
			}
		default:
			return platform.ErrNotFound
		}
		if err := s.change(c, r, sp); err != nil {
			return err
		}
		return c.Go(draw(r), "")
	})
	s.Member("POST /app/routes/{id}/links", "editor", func(c *ctx) error {
		r, sp, err := s.editable(c)
		if err != nil {
			return err
		}
		what, ru := c.F("what"), c.F("rule")
		if sp.Entries == "" {
			return fail("Point at a value in the list first. Then Wayleave knows what an entry is.")
		}
		switch what {
		case "next":
			sp.Next = ru
			if sp.Pages < 2 {
				sp.Pages = 5
			}
		case "follow":
			sp.Follow = ru
			if ru == "" {
				sp.Cols = slices.DeleteFunc(sp.Cols, func(x Col) bool { return x.From == "inner" })
			}
		default:
			return platform.ErrNotFound
		}
		if err := s.change(c, r, sp); err != nil {
			return err
		}
		if what == "follow" {
			if _, err := s.DB.Run("DELETE FROM copies WHERE route_id=? AND kind='inner' AND drawing=1 AND run_id=0", r.I("id")); err != nil {
				return err
			}
			_, _ = s.DB.Run("UPDATE copies SET drawing=0 WHERE route_id=? AND kind='inner'", r.I("id"))
			if ru != "" {
				if err := s.sampleInner(c, r, sp); err != nil {
					return c.Fail(draw(r), err.Error())
				}
				return c.Go(draw(r)+"?on=inner", "Here are the pages of the first two entries. Point at what you want from them.")
			}
		}
		return c.Go(draw(r), "")
	})
	s.Member("POST /app/routes/{id}/steps", "editor", func(c *ctx) error {
		r, sp, err := s.editable(c)
		if err != nil {
			return err
		}
		if err := s.readSteps(c, &sp); err != nil {
			return err
		}
		if err := s.change(c, r, sp); err != nil {
			return err
		}
		return c.Go(draw(r), "Saved.")
	})
	s.Member("POST /app/routes/{id}/confirm", "editor", func(c *ctx) error {
		r, sp, err := s.editable(c)
		if err != nil {
			return err
		}
		if len(sp.Cols) == 0 {
			return fail("The route has no column yet. Point at a value on the page.")
		}
		if err := sp.check(); err != nil {
			return err
		}
		by, at := "", int64(0)
		if ps := sp.personal(); len(ps) > 0 {
			if c.F("personal") != "1" {
				return fail("“%s” looks like data about people (%s). Tick the box to confirm that you may collect it, or remove the column.", ps[0].Name, ps[0].Personal)
			}
			by, at = c.User.S("name"), platform.Now()
			c.Audit("route.personal", fmt.Sprintf("%s: %s, %s", r.S("name"), ps[0].Name, ps[0].Personal))
		}
		n, err := s.DB.Changed("UPDATE routes SET state='ready', personal_by=?, personal_at=?, trouble='', broken='', updated_at=? WHERE id=? AND rev=?", by, at, platform.Now(), r.I("id"), strconv.Itoa(int(Row{"n": c.F("rev")}.I("n"))))
		if err != nil {
			return err
		}
		if n == 0 {
			return fail("The route changed since you opened this page. Look at the steps again.")
		}
		c.Audit("route.confirm", r.S("name"))
		return c.Go("/app/routes/"+r.S("id"), "The route is ready. Start it once to see the first table.")
	})
	s.Member("POST /app/routes/{id}/again", "editor", func(c *ctx) error {
		r, sp, err := s.editable(c)
		if err != nil {
			return err
		}
		if n := c.F("run"); n != "" { // repair on the copy that the failed run brought along
			run, _, err := s.run(c, Row{"n": n}.I("n"))
			if err != nil || run.I("route_id") != r.I("id") {
				return platform.ErrNotFound
			}
			cs, _ := s.DB.All("SELECT id,kind FROM copies WHERE run_id=? ORDER BY id", run.I("id"))
			pick, inner := []int64{}, 0
			for _, x := range cs {
				if x.S("kind") == "list" && len(pick) == inner {
					pick = append(pick, x.I("id"))
				} else if x.S("kind") == "inner" && inner < 2 {
					pick = append(pick, x.I("id"))
					inner++
				}
			}
			if len(pick) > 0 && cs[0].S("kind") == "list" {
				err = s.tx(func(x *sql.Tx) error {
					if _, err := x.Exec("UPDATE copies SET drawing=0 WHERE route_id=?", r.I("id")); err != nil {
						return err
					}
					for _, id := range pick {
						if _, err := x.Exec("UPDATE copies SET drawing=1 WHERE id=?", id); err != nil {
							return err
						}
					}
					_, err := x.Exec("DELETE FROM copies WHERE route_id=? AND run_id=0", r.I("id"))
					return err
				})
				if err != nil {
					return err
				}
				return c.Go(draw(r), "This is the page as the last run met it. No new visit was needed.")
			}
		}
		pg, d, text, err := s.fetch(c, sp.Start[0])
		if err != nil {
			return err
		}
		err = s.tx(func(x *sql.Tx) error {
			if _, err := x.Exec("UPDATE copies SET drawing=0 WHERE route_id=? AND kind='list'", r.I("id")); err != nil {
				return err
			}
			if _, err := x.Exec("DELETE FROM copies WHERE route_id=? AND kind='list' AND run_id=0", r.I("id")); err != nil {
				return err
			}
			_, err := s.keepCopy(x, c.WSID(), r.I("id"), "list", pg, d, text)
			return err
		})
		if err != nil {
			return err
		}
		return c.Go(draw(r), "This is the page as it is now.")
	})
	s.Member("POST /app/routes/{id}/entries", "editor", func(c *ctx) error {
		r, sp, err := s.editable(c)
		if err != nil {
			return err
		}
		if c.F("entries") == "" {
			return fail("The rule for the entries is empty.")
		}
		sp.Entries = c.F("entries")
		if co := sp.col(c.F("id")); co != nil && c.F("from") == "entry" {
			co.Rule = c.F("rule")
		}
		if err := s.change(c, r, sp); err != nil {
			return err
		}
		return c.Go(draw(r), "The entries are found again. Look at the columns that still find nothing.")
	})
}

func onOf(from string) string {
	if from == "inner" {
		return "inner"
	}
	return "list"
}

// sampleInner fetches the pages of the first two entries, so that rules can be tried on both.
func (s *service) sampleInner(c *ctx, r Row, sp Spec) error {
	list, _, err := s.drawing(r)
	if err != nil || list == nil {
		return either(err, fail("The page of the list is missing. Load it again."))
	}
	d, err := s.open(list.I("id"))
	if err != nil {
		return err
	}
	links := []string{}
	for _, e := range sp.readList(d).entries {
		if e.link != "" && !slices.Contains(links, e.link) && len(links) < 2 {
			links = append(links, e.link)
		}
	}
	if len(links) == 0 {
		return fail("None of the entries has a link at this place.")
	}
	for i, l := range links {
		pg, d, text, err := s.fetch(c, l)
		if err != nil {
			if i > 0 {
				return nil // one page is enough to go on
			}
			return err
		}
		if err := s.tx(func(x *sql.Tx) error {
			_, err := s.keepCopy(x, c.WSID(), r.I("id"), "inner", pg, d, text)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *service) addColumn(c *ctx, r Row, sp Spec) error {
	list, inner, err := s.drawing(r)
	if err != nil {
		return err
	}
	o := option{From: c.F("from"), Rule: c.F("rule"), Entries: c.F("entries"), Take: c.F("take"), Kind: c.F("kind"), After: c.F("after"), Before: c.F("before"), Format: c.F("format"), Order: c.F("order"), Name: c.F("name")}
	entries := sp.Entries
	if entries == "" && o.From == "entry" {
		if len(sp.Cols) > 0 && c.F("id") == "" || o.Entries == "" {
			return fail("This route reads one entry from each page. Remove its columns to make it a list.")
		}
		if _, err := page.ParseRule(o.Entries); err != nil {
			return fail("The rule for the entries cannot be used: %s.", err)
		}
		entries = o.Entries
	}
	src := inner
	if o.From != "inner" {
		src = []Row{}
		if list != nil {
			src = append(src, list)
		}
	}
	docs := s.openAll(src)
	if len(docs) == 0 {
		return fail("The page copy for this column is missing. Load the page again.")
	}
	if err := measure(&o, entries, docs); err != nil {
		return err
	}
	if o.Count == 0 {
		return fail("This rule finds nothing on the page.")
	}
	col := o.col()
	if id := c.F("id"); id != "" {
		old := sp.col(id)
		if old == nil {
			return platform.ErrNotFound
		}
		col.ID = id
		*old = col
	} else {
		sp.LastID++
		col.ID = "c" + strconv.Itoa(sp.LastID)
		sp.Cols = append(sp.Cols, col)
	}
	if sp.Entries = entries; sp.Entries != "" && sp.Next == "" && len(sp.Cols) == 1 && c.F("id") == "" {
		if g := docs[0].NextLink(nil); g != nil && g.Rule != nil {
			sp.Next = g.Rule.String()
		}
	}
	if err := s.change(c, r, sp); err != nil {
		return err
	}
	if i := c.F("idea"); i != "" {
		return s.dropIdea(r, i)
	}
	return nil
}

func (s *service) readSteps(c *ctx, sp *Spec) error {
	start := []string{}
	for _, l := range strings.Fields(c.F("start")) {
		u, err := s.visitor.Clean(l)
		if err != nil {
			return platform.UserError(platform.Trunc(80, l) + ": " + err.Error())
		}
		if !slices.Contains(start, u.String()) {
			start = append(start, u.String())
		}
	}
	sp.Start = start
	sp.Pages, sp.Max = int(Row{"n": c.F("pages")}.I("n")), int(Row{"n": c.F("max")}.I("n"))
	sp.Key, sp.EmptyOK = c.F("key"), c.F("empty_ok") == "1"
	cond := func(i string) *Cond {
		if c.F("col"+i) == "" {
			return nil
		}
		return &Cond{Col: c.F("col" + i), Op: c.F("op" + i), Val: platform.Trunc(200, c.F("val"+i))}
	}
	sp.Filter = []Cond{}
	for i := range 11 {
		if f := cond(strconv.Itoa(i)); f != nil {
			sp.Filter = append(sp.Filter, *f)
		}
	}
	sp.Stop = cond("stop")
	sp.Join = nil
	if id := (Row{"n": c.F("list")}).I("n"); id > 0 {
		l, err := s.DB.One("SELECT * FROM lists WHERE id=? AND workspace_id=?", id, c.WSID())
		if err != nil || l == nil {
			return fail("This own list does not exist.")
		}
		own, err := readOwnList(l.S("body"), c.F("with"))
		if err != nil {
			return err
		}
		mode := c.F("mode")
		if mode != "only" && mode != "without" {
			mode = "add"
		}
		sp.Join = &Join{List: id, Col: c.F("joincol"), With: own.head[own.key], Mode: mode}
		if mode != "without" {
			for i, h := range own.head {
				if i != own.key && len(sp.Join.Add) < 10 {
					sp.Join.Add = append(sp.Join.Add, h)
				}
			}
		}
	}
	return nil
}

// point answers a click on the page copy.
func (s *service) point(c *ctx) error {
	say := func(err error) error {
		var ue platform.UserError
		if errors.As(err, &ue) {
			return c.JSON(200, Row{"error": ue.Error()})
		}
		return err
	}
	r, sp, err := s.editable(c)
	if err != nil {
		return err
	}
	var in struct {
		Copy  int64   `json:"copy"`
		Mode  string  `json:"mode"`
		Nodes []int   `json:"nodes"`
		Text  string  `json:"text"`
		Fresh bool    `json:"fresh"`
		Try   *option `json:"try"`
	}
	if err := json.NewDecoder(c.R.Body).Decode(&in); err != nil {
		return c.JSON(400, Row{"error": "The request is not readable."})
	}
	list, inner, err := s.drawing(r)
	if err != nil {
		return err
	}
	isInner := slices.ContainsFunc(inner, func(x Row) bool { return x.I("id") == in.Copy })
	src := []Row{}
	if isInner { // the page that was clicked comes first
		for _, x := range inner {
			if x.I("id") == in.Copy {
				src = append([]Row{x}, src...)
			} else {
				src = append(src, x)
			}
		}
	} else if list != nil && list.I("id") == in.Copy {
		src = append(src, list)
	}
	docs := s.openAll(src)
	if len(docs) == 0 {
		return platform.ErrNotFound
	}
	if in.Fresh {
		sp.Entries, sp.Cols = "", nil
	}
	if in.Try != nil {
		entries := sp.Entries
		if entries == "" {
			entries = in.Try.Entries
		}
		if in.Try.From == "inner" != isInner {
			return say(fail("This column belongs to the other page."))
		}
		if err := measure(in.Try, entries, docs); err != nil {
			return say(err)
		}
		return c.JSON(200, Row{"options": []option{*in.Try}})
	}
	d := docs[0]
	nodes := []*html.Node{}
	for _, n := range in.Nodes {
		if n < 0 || n >= len(d.Nodes) || len(nodes) >= 10 {
			return say(fail("This place does not exist on the page any more."))
		}
		nodes = append(nodes, d.Nodes[n])
	}
	if in.Text != "" {
		m := d.Holding(in.Text)
		if len(m) == 0 {
			return say(fail("The page has no place with exactly this text."))
		}
		nodes = append(nodes, m[0])
	}
	if len(nodes) == 0 {
		return say(fail("Point at a place on the page."))
	}
	out, err := suggest(sp, isInner, docs, nodes, in.Mode)
	if err != nil {
		return say(err)
	}
	ns := []int{}
	for _, n := range nodes {
		ns = append(ns, d.Number(n))
	}
	return c.JSON(200, Row{"options": out, "nodes": ns})
}

const copyStyle = `html{background:#fff}body{margin:0;padding:18px;font:14px/1.45 "Avenir Next","Segoe UI",system-ui,sans-serif;color:#1b1c1e;overflow-wrap:anywhere}h1,h2,h3,h4{line-height:1.2;margin:.5em 0 .3em}h1{font-size:1.5em}h2{font-size:1.25em}h3,h4,h5,h6{font-size:1.05em}p{margin:.25em 0}ul,ol{padding-left:18px;margin:.3em 0}table{border-collapse:collapse}td,th{border:1px solid #d5d7da;padding:4px 8px;text-align:left}dl{margin:.3em 0}dt{color:#5c6066;font-size:.9em}dd{margin:0 0 .3em}span,b,em,i,small,strong,time{padding:0 1px}.link{color:#1c4f9c;text-decoration:underline}.pic,.none,.field{border:1px dashed #a9adb3;color:#5c6066;font-size:.85em;padding:2px 6px;display:inline-block;margin:2px 0}.press{border:1px solid #a9adb3;border-radius:4px;padding:1px 8px}article,li,tr,section{scroll-margin:80px}[data-n]{cursor:crosshair}.over{outline:2px solid #1b1c1e;outline-offset:1px}.like{background:#ffe27a}.picked{background:#ffc400;outline:2px solid #1b1c1e}.m0{background:#d9efe0}.m1{background:#dbe6fa}.m2{background:#f7dcd3}.m3{background:#e8def6}.m4{background:#d5eef0}.m5{background:#f3e6c9}.m6{background:#f6d8e6}.m7{background:#e3e8d0}.still [data-n]{cursor:default}.cut{color:#5c6066;border-top:1px solid #d5d7da;padding-top:8px}`

// showCopy sends a page copy. It is built from a list of harmless tags, gets no rights in the browser and loads nothing.
func (s *service) showCopy(c *ctx) error {
	cp, err := s.DB.One("SELECT id,route_id,url,body FROM copies WHERE id=? AND workspace_id=?", c.ID("id"), c.WSID())
	if err != nil || cp == nil {
		return either(err, platform.ErrNotFound)
	}
	if _, err := s.route(c, cp.I("route_id")); err != nil {
		return err
	}
	d, err := s.open(cp.I("id"))
	if err != nil {
		return err
	}
	nonce, class := platform.Token(12), ""
	if c.F("at") != "" {
		class = ` class="still" data-at="` + strconv.FormatInt(Row{"n": c.F("at")}.I("n"), 10) + `"`
	}
	h := c.W.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'nonce-"+nonce+"'; script-src 'nonce-"+nonce+"'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'; sandbox allow-scripts")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "private, no-store")
	_, err = c.W.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><title>Page copy</title><style nonce="` + nonce + `">` + copyStyle + `</style></head><body` + class + `>` + d.Copy(4<<20) + `<script nonce="` + nonce + `" src="/static/pick.js"></script></body></html>`))
	return err
}
