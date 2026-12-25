package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/page"
	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/platform"
)

// drawPage collects everything for the drawing table.
func (s *service) drawPage(c *ctx, r Row, sp Spec) (Row, error) {
	list, inner, err := s.drawing(r)
	if err != nil {
		return nil, err
	}
	on := "list"
	cur := list
	if c.F("on") == "inner" && len(inner) > 0 {
		on, cur = "inner", inner[0]
		if c.F("n") == "2" && len(inner) > 1 {
			on, cur = "inner2", inner[1]
		}
	}
	d := Row{"Title": r.S("name"), "R": r, "Sp": sp, "On": on, "Cur": cur, "List": list, "Inner": inner, "Model": s.model(c.WS).Ready(), "Ideas": ideasOf(r), "Personal": sp.personal(), "Ops": ops, "Broken": strings.Split(r.S("broken"), ",")}
	type col struct {
		Col
		Count, Of int
		Lost      bool
		Colour    int
	}
	cols, marks := []col{}, Row{}
	ldocs, idocs := []*page.Doc{}, s.openAll(inner)
	if list != nil {
		ldocs = s.openAll([]Row{list})
	}
	entries := 0
	if len(ldocs) > 0 && sp.Entries != "" {
		entries = len(ldocs[0].Find(rule(sp.Entries), nil, maxRows))
	}
	for i, x := range sp.Cols {
		o := option{From: x.From, Rule: x.Rule, Take: x.Take, Kind: x.Kind, After: x.After, Before: x.Before, Format: x.Format, Order: x.Order, Name: x.Name}
		docs := ldocs
		if x.From == "inner" {
			docs = idocs
			if on == "inner2" && len(idocs) == 2 {
				docs = []*page.Doc{idocs[1], idocs[0]}
			}
		}
		if len(docs) > 0 {
			_ = measure(&o, sp.Entries, docs)
		}
		cols = append(cols, col{x, o.Count, o.Of, o.Count == 0, i % 8})
		if (x.From == "inner") == (on != "list") {
			for _, n := range o.Marks {
				marks[strconv.Itoa(n)] = i % 8
			}
		}
	}
	mb, _ := json.Marshal(marks)
	d["Cols"], d["Marks"], d["Entries"], d["EntriesLost"] = cols, string(mb), entries, sp.Entries != "" && entries == 0
	d["NextFound"] = len(ldocs) > 0 && sp.Next != "" && len(ldocs[0].Find(rule(sp.Next), nil, 1)) > 0
	d["Links"] = 0
	// the first entries as they will look in the table
	preview := [][]Cell{}
	if len(ldocs) > 0 {
		got := sp.readList(ldocs[0])
		links := 0
		for _, e := range got.entries {
			if e.link != "" {
				links++
			}
		}
		d["Links"] = links
		for i, e := range got.entries {
			if i >= 8 {
				break
			}
			var in map[string]Cell
			for k, x := range inner {
				if k < len(idocs) && (x.S("url") == e.link || k == i) {
					in = sp.readInner(idocs[k])
				}
			}
			line := []Cell{}
			for _, x := range sp.Cols {
				if x.From == "inner" {
					if in == nil {
						line = append(line, Cell{Ask: "later"})
					} else {
						line = append(line, in[x.ID])
					}
					continue
				}
				line = append(line, e.cells[x.ID])
			}
			preview = append(preview, line)
		}
		d["More"] = max(0, len(got.entries)-8)
	}
	d["Preview"] = preview
	d["Lists"], _ = s.DB.All("SELECT id,name,body FROM lists WHERE workspace_id=? ORDER BY name LIMIT 200", c.WSID())
	conds := []Cond{}
	conds = append(conds, sp.Filter...)
	d["Conds"] = append(conds, Cond{})
	d["Stop"] = Cond{}
	if sp.Stop != nil {
		d["Stop"] = *sp.Stop
	}
	d["Join"] = Join{}
	if sp.Join != nil {
		d["Join"] = *sp.Join
	}
	d["Start"] = strings.Join(sp.Start, "\n")
	return d, nil
}

// station is one stop on the map of a route.
type station struct {
	Kind, Title, Text, Note string
	X, Y                    int
	Bad                     bool
}

type trail struct {
	Stations []station
	Path     string
	Loop     string
	W, H     int
}

// draw places the steps of a route on a map. The way winds from row to row like a path on a slope.
func (sp Spec) trail(run Row, broken string) trail {
	bad := strings.Split(broken, ",")
	st := []station{}
	add := func(kind, title, text string, isBad bool) {
		st = append(st, station{Kind: kind, Title: title, Text: text, Bad: isBad})
	}
	names := func(from ...string) (string, bool) {
		out, b := []string{}, false
		for _, c := range sp.Cols {
			if slices.Contains(from, c.From) {
				out = append(out, c.Name)
				b = b || slices.Contains(bad, c.ID)
			}
		}
		return strings.Join(out, ", "), b
	}
	many := func(n int, one, more string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, more)
	}
	first := siteOf(sp.Start[0])
	if first == "site.example" {
		first = "an address of yours"
	}
	if len(sp.Start) > 1 {
		first = many(len(sp.Start), "address", "addresses")
	}
	add("start", "Open", first, false)
	if sp.Entries != "" {
		t := "each entry of the list"
		if run != nil {
			t = many(int(run.I("found")), "entry on the lists", "entries on the lists")
		}
		add("entries", "Find", t, slices.Contains(bad, "entries"))
	}
	if n, b := names("entry", "page"); n != "" {
		add("take", "Take", n, b)
	}
	if n, b := names("inner"); sp.Follow != "" {
		add("follow", "Follow", "the page of each entry", slices.Contains(bad, "follow"))
		if n != "" {
			add("take", "Take there", n, b)
		}
	}
	loopAt := -1
	if sp.Next != "" && sp.Pages > 1 {
		add("next", "Next page", fmt.Sprintf("up to %d pages", sp.Pages), false)
		loopAt = len(st) - 1
	}
	if sp.Join != nil {
		add("join", map[string]string{"add": "Add", "only": "Keep", "without": "Leave out"}[sp.Join.Mode], map[string]string{"add": "columns from an own list", "only": "what is in an own list", "without": "what is in an own list"}[sp.Join.Mode], false)
	}
	if len(sp.Filter) > 0 {
		w := []string{}
		for _, f := range sp.Filter {
			w = append(w, f.words(sp))
		}
		add("filter", "Keep if", strings.Join(w, " and "), false)
	}
	if sp.Stop != nil {
		add("stop", "End when", sp.Stop.words(sp), false)
	}
	res := many(len(sp.Cols), "column", "columns")
	if run != nil {
		res = many(int(run.I("kept")), "entry", "entries")
	}
	add("table", "Table", res, false)
	const perRow, dx, dy, left, top = 4, 250, 150, 95, 62
	t := trail{W: left*2 + dx*(perRow-1) + 40, H: top*2 + dy*((len(st)-1)/perRow) + 30}
	for i := range st {
		row, k := i/perRow, i%perRow
		if row%2 == 1 {
			k = perRow - 1 - k
		}
		st[i].X, st[i].Y = left+k*dx, top+row*dy+(i%2)*14
	}
	var b strings.Builder
	for i, p := range st {
		if i == 0 {
			fmt.Fprintf(&b, "M%d %d", p.X, p.Y)
			continue
		}
		q := st[i-1]
		if i%perRow == 0 { // the bend at the end of a row
			side := 78
			if p.X < t.W/2 {
				side = -78
			}
			fmt.Fprintf(&b, " C%d %d %d %d %d %d", q.X+side, q.Y+10, p.X+side, p.Y-10, p.X, p.Y)
			continue
		}
		m := (p.X + q.X) / 2
		fmt.Fprintf(&b, " C%d %d %d %d %d %d", m, q.Y-16, m, p.Y+16, p.X, p.Y)
	}
	t.Path = b.String()
	if loopAt > 1 {
		a, z := st[loopAt], st[1]
		t.Loop = fmt.Sprintf("M%d %d C%d %d %d %d %d %d", a.X, a.Y, a.X, a.Y-60, z.X+165, z.Y+75, z.X+14, z.Y+4)
		if a.Y-z.Y < 60 {
			t.Loop = fmt.Sprintf("M%d %d C%d %d %d %d %d %d", a.X, a.Y, a.X-40, a.Y-78, z.X+40, z.Y-78, z.X, z.Y)
		}
	}
	t.Stations = st
	return t
}

const runCounts = `SELECT n.*, u.name AS who, r.name AS route, r.private, r.accepted_run, (SELECT COUNT(*) FROM run_rows w WHERE w.run_id=n.id AND w.state='keep') AS kept, (SELECT COUNT(*) FROM run_rows w WHERE w.run_id=n.id AND w.state='out') AS dropped, (SELECT COUNT(*) FROM run_rows w WHERE w.run_id=n.id AND w.state='open') AS unread,
(SELECT COUNT(*) FROM run_pages p WHERE p.run_id=n.id) AS pages, (SELECT COUNT(*) FROM run_pages p WHERE p.run_id=n.id AND p.state='done') AS read, (SELECT COUNT(*) FROM run_pages p WHERE p.run_id=n.id AND p.state='failed') AS missed, (SELECT COALESCE(SUM(found),0) FROM run_pages p WHERE p.run_id=n.id AND p.kind='list') AS found
FROM runs n JOIN routes r ON r.id=n.route_id LEFT JOIN users u ON u.id=n.user_id `

func (s *service) routeRoutes() {
	s.Member("GET /app/routes", "viewer", func(c *ctx) error {
		q := strings.TrimSpace(c.F("q"))
		rs, err := s.DB.All("SELECT r.*, u.name AS who, (SELECT n.state FROM runs n WHERE n.route_id=r.id ORDER BY n.id DESC LIMIT 1) AS last_state, (SELECT n.id FROM runs n WHERE n.route_id=r.id ORDER BY n.id DESC LIMIT 1) AS last_run, (SELECT n.created_at FROM runs n WHERE n.route_id=r.id ORDER BY n.id DESC LIMIT 1) AS last_at, (SELECT n.review FROM runs n WHERE n.route_id=r.id ORDER BY n.id DESC LIMIT 1) AS last_review, (SELECT COUNT(*) FROM run_rows w WHERE w.run_id=r.accepted_run AND w.state='keep') AS entries FROM routes r LEFT JOIN users u ON u.id=r.user_id WHERE r.workspace_id=? AND "+mine+" ORDER BY r.updated_at DESC, r.id DESC", c.WSID(), c.UID())
		if err != nil {
			return err
		}
		if q != "" {
			f := page.Fold(q)
			rs = slices.DeleteFunc(rs, func(r Row) bool {
				return !strings.Contains(page.Fold(r.S("name")+" "+r.S("site")+" "+r.S("note")), f)
			})
		}
		return c.Render("routes", Row{"Title": "Routes", "Rows": rs, "Q": q})
	})
	s.Member("GET /app/routes/{id}", "viewer", func(c *ctx) error {
		r, sp, err := s.editable(c)
		if err != nil {
			return err
		}
		runs, err := s.DB.All(runCounts+"WHERE n.route_id=? ORDER BY n.id DESC LIMIT 12", r.I("id"))
		if err != nil {
			return err
		}
		d := Row{"Title": r.S("name"), "R": r, "Sp": sp, "Runs": runs, "Site": s.siteRule(c.WSID(), r.S("site")), "Open1": sp.Start[0]}
		if s.visitor.Practice[r.S("site")] != nil {
			d["Open1"] = practicePath(sp.Start[0])
		}
		var last Row
		if len(runs) > 0 {
			last = runs[0]
			d["Last"] = last
			d["Open"] = last.S("state") == "running" || last.S("state") == "waiting" || last.S("state") == "paused"
		}
		if last != nil && last.S("rev") != r.S("rev") {
			last = nil
		}
		d["Map"] = sp.trail(last, r.S("broken"))
		if id := r.I("accepted_run"); id > 0 {
			if run, _ := s.DB.One(runCounts+"WHERE n.id=?", id); run != nil {
				t, err := s.table(run)
				if err != nil {
					return err
				}
				d["Counts"], d["Table"] = run, s.view(t, run, 12)
			}
		}
		return c.Render("route", d)
	})
	s.Member("POST /app/routes/{id}/run", "editor", func(c *ctx) error {
		r, err := s.route(c, c.ID("id"))
		if err != nil {
			return err
		}
		id, err := s.start(r, c.UID(), "person")
		if err != nil {
			return err
		}
		c.Audit("run.start", r.S("name"))
		return c.Go(fmt.Sprintf("/app/walks/%d", id), "")
	})
	s.Member("GET /app/routes/{id}/use", "viewer", func(c *ctx) error { return s.usePage(c, c.ID("id"), nil) })
	s.Member("POST /app/routes/{id}/plan", "editor", func(c *ctx) error {
		r, err := s.route(c, c.ID("id"))
		if err != nil {
			return err
		}
		if r.I("user_id") != c.UID() && !c.Can("manager") {
			return fail("Only the person who made the route or a manager can change this.")
		}
		every, clock, day := c.F("every"), c.F("clock"), Row{"n": c.F("day")}.I("n")
		if !slices.Contains([]string{"", "6h", "day", "weekday", "week", "month"}, every) {
			return fail("Choose how often the route runs.")
		}
		var next int64
		if every != "" {
			u, err := s.DB.One("SELECT timezone FROM users WHERE id=?", r.I("user_id"))
			if err != nil {
				return err
			}
			if next = following(every, clock, day, u.S("timezone"), s.now()); next == 0 {
				return fail("Enter a time such as 06:30 and a day that fits.")
			}
		}
		trust := int64(-1)
		if c.F("review") == "calm" {
			trust = min(max(Row{"n": c.F("trust")}.I("n"), 0), 100)
		}
		if _, err := s.DB.Run("UPDATE routes SET every=?, clock=?, day=?, next_at=?, trust=? WHERE id=?", every, clock, day, next, trust, r.I("id")); err != nil {
			return err
		}
		c.Audit("route.plan", r.S("name")+": "+every)
		return c.Go("/app/routes/"+r.S("id")+"/use", "Saved.")
	})
	s.Member("POST /app/routes/{id}/name", "editor", func(c *ctx) error {
		r, err := s.route(c, c.ID("id"))
		if err != nil {
			return err
		}
		name := platform.Trunc(80, c.F("name"))
		if name == "" {
			return fail("The route needs a name.")
		}
		private := r.B("private")
		if r.I("user_id") == c.UID() {
			private = c.F("private") == "1"
		}
		if _, err := s.DB.Run("UPDATE routes SET name=?, note=?, private=? WHERE id=?", name, platform.Trunc(1000, c.F("note")), private, r.I("id")); err != nil {
			return err
		}
		return c.Go("/app/routes/"+r.S("id")+"/use", "Saved.")
	})
	s.Member("POST /app/routes/{id}/delete", "editor", func(c *ctx) error {
		r, err := s.route(c, c.ID("id"))
		if err != nil {
			return err
		}
		if r.I("user_id") != c.UID() && !c.Can("manager") {
			return fail("Only the person who made the route or a manager can delete it.")
		}
		if _, err := s.DB.Run("DELETE FROM routes WHERE id=?", r.I("id")); err != nil {
			return err
		}
		c.Audit("route.delete", r.S("name"))
		return c.Go("/app/routes", "The route, its tables and its page copies are deleted.")
	})
	s.Member("POST /app/routes/{id}/ideas", "editor", func(c *ctx) error {
		r, sp, err := s.editable(c)
		if err != nil {
			return err
		}
		to := "/app/routes/" + r.S("id") + "/draw"
		if d := c.F("drop"); d != "" {
			return either(s.dropIdea(r, d), c.Go(to, ""))
		}
		is, err := s.askModel(c, r, sp, c.F("wish"))
		if err != nil {
			return err
		}
		if err := s.keepIdeas(r, is); err != nil {
			return err
		}
		return c.Go(to, "The model proposes these steps. Nothing is part of the route until you accept it.")
	})
}

func (s *service) usePage(c *ctx, id int64, more Row) error {
	r, err := s.route(c, id)
	if err != nil {
		return err
	}
	ds, err := s.DB.All("SELECT * FROM deliveries WHERE route_id=? ORDER BY id DESC LIMIT 8", id)
	if err != nil {
		return err
	}
	host := ""
	if h := s.Open(r.S("hook_url")); h != "" {
		host = siteOf(h) // the full address can hold a secret
	}
	tz, _ := s.DB.One("SELECT timezone FROM users WHERE id=?", r.I("user_id"))
	d := Row{"Title": r.S("name"), "R": r, "Hook": host, "Deliveries": ds, "Base": s.Cfg.BaseURL, "Zone": tz.S("timezone"), "Mine": r.I("user_id") == c.UID(), "May": c.Can("editor") && (r.I("user_id") == c.UID() || c.Can("manager"))}
	for k, v := range more {
		d[k] = v
	}
	return c.Render("route_use", d)
}

// shown is a table for the screen.
type shown struct {
	Head []string
	Rows []shownRow
	More int
}

type shownRow struct {
	ID          int64
	Diff, State string
	Why         string
	Cells       []shownCell
	Page        string
	At          int64
	Incomplete  bool
}

type shownCell struct {
	ID, V, Raw, Ask, Old string
	Moved, Link, Picture bool
	Number               bool
}

func (s *service) view(t table, run Row, limit int) shown {
	sp := parseSpec(run.S("spec"))
	out := shown{Head: t.Head}
	for i, r := range t.Rows {
		if i >= limit {
			out.More = len(t.Rows) - limit
			break
		}
		cells, old := parseCells(r.S("cells")), map[string]string{}
		_ = json.Unmarshal([]byte(r.S("old")), &old)
		row := shownRow{ID: r.I("id"), Diff: r.S("diff"), State: r.S("state"), Why: r.S("why")}
		p := t.Page[r.I("page_id")]
		if in := t.Page[r.I("inner_id")]; in != nil {
			row.Incomplete = in.I("copy_id") == 0
		}
		row.Page, row.At = p.S("url"), p.I("at")
		for _, id := range t.IDs {
			c := cells[id]
			x := shownCell{ID: id, V: c.V, Raw: c.Raw, Ask: c.Ask}
			if co := sp.col(id); co != nil {
				x.Link, x.Picture, x.Number = co.Take == "link", co.Take == "image", co.Kind == "number"
			}
			if o, ok := old[id]; ok {
				x.Moved, x.Old = true, o
			}
			row.Cells = append(row.Cells, x)
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

func (s *service) runRoutes() {
	s.Member("GET /app/walks", "viewer", func(c *ctx) error {
		where, args := "WHERE n.workspace_id=? AND "+mine, []any{c.WSID(), c.UID()}
		if c.F("show") == "review" {
			where += " AND n.review='open' AND n.id>r.accepted_run"
		}
		rs, err := s.DB.All(runCounts+where+" ORDER BY n.id DESC LIMIT 60", args...)
		if err != nil {
			return err
		}
		return c.Render("runs", Row{"Title": "Runs", "Rows": rs, "Show": c.F("show")})
	})
	s.Member("GET /app/walks/{id}", "viewer", func(c *ctx) error {
		_, r, err := s.run(c, c.ID("id"))
		if err != nil {
			return err
		}
		run, err := s.DB.One(runCounts+"WHERE n.id=?", c.ID("id"))
		if err != nil {
			return err
		}
		t, err := s.table(run)
		if err != nil {
			return err
		}
		show := c.F("show")
		where := map[string]string{"new": "state='keep' AND diff='new'", "changed": "state='keep' AND diff='changed'", "out": "state='out'", "held": "state='held'"}[show]
		if where != "" {
			if t.Rows, err = s.DB.All("SELECT * FROM run_rows WHERE run_id=? AND "+where+" ORDER BY id LIMIT 400", run.I("id")); err != nil {
				return err
			}
		} else if show == "look" {
			t.Rows = slices.DeleteFunc(t.Rows, func(w Row) bool { return !strings.Contains(w.S("cells"), `"ask":`) })
		} else if show != "gone" {
			show = ""
		}
		sp := parseSpec(run.S("spec"))
		notes := []string{}
		_ = json.Unmarshal([]byte(run.S("notes")), &notes)
		pages, err := s.DB.All("SELECT * FROM run_pages WHERE run_id=? ORDER BY id LIMIT 300", run.I("id"))
		if err != nil {
			return err
		}
		d := Row{"Title": r.S("name"), "Run": run, "R": r, "Table": s.view(t, run, 400), "Show": show, "Notes": notes, "Pages": pages, "Counts": run.I("id") == r.I("accepted_run"), "Older": run.I("id") < r.I("accepted_run"), "Held": s.DB.Int("SELECT COUNT(*) FROM run_rows WHERE run_id=? AND state='held'", run.I("id")), "Live": run.S("state") == "running" || run.S("state") == "waiting", "Active": run.S("state") == "running" || run.S("state") == "waiting" || run.S("state") == "paused"}
		if show == "gone" {
			var gone []struct{ Cells map[string]Cell }
			_ = json.Unmarshal([]byte(run.S("gone")), &gone)
			g := [][]string{}
			for _, x := range gone {
				line := []string{}
				for _, co := range sp.Cols {
					line = append(line, x.Cells[co.ID].V)
				}
				g = append(g, line)
			}
			head := []string{}
			for _, co := range sp.Cols {
				head = append(head, co.Name)
			}
			d["Gone"], d["GoneHead"] = g, head
		}
		return c.Render("run_page", d)
	})
	s.Member("GET /app/walks/{id}/cells/{row}/{col}", "viewer", func(c *ctx) error {
		run, r, err := s.run(c, c.ID("id"))
		if err != nil {
			return err
		}
		w, err := s.DB.One("SELECT * FROM run_rows WHERE id=? AND run_id=?", c.ID("row"), run.I("id"))
		if err != nil || w == nil {
			return platform.ErrNotFound
		}
		sp, id := parseSpec(run.S("spec")), c.R.PathValue("col")
		cell, co := parseCells(w.S("cells"))[id], sp.col(id)
		if co == nil {
			return platform.ErrNotFound
		}
		p, _ := s.DB.One("SELECT p.*, (SELECT COUNT(*) FROM copies c WHERE c.id=p.copy_id) AS kept, (SELECT c.skipped FROM copies c WHERE c.id=p.copy_id) AS skipped FROM run_pages p WHERE p.id=? AND p.run_id=?", cell.P, run.I("id"))
		if p == nil {
			p = Row{}
		}
		return c.Render("cell", Row{"Title": co.Name, "Run": run, "R": r, "Cell": cell, "Col": co, "W": w, "P": p, "Practice": s.visitor.Practice[siteOf(p.S("url"))] != nil, "PracticePath": practicePath(p.S("url"))})
	})
	act := func(name string, fn func(c *ctx, run, r Row) (string, error)) {
		s.Member("POST /app/walks/{id}/"+name, "editor", func(c *ctx) error {
			run, r, err := s.run(c, c.ID("id"))
			if err != nil {
				return err
			}
			msg, err := fn(c, run, r)
			if err != nil {
				return err
			}
			c.Audit("run."+name, r.S("name")+", run "+run.S("id"))
			return c.Go("/app/walks/"+run.S("id"), msg)
		})
	}
	act("pause", func(c *ctx, run, r Row) (string, error) {
		n, err := s.DB.Changed("UPDATE runs SET state='paused', message='Paused by a person.', wake_at=0, updated_at=? WHERE id=? AND state IN ('running','waiting')", platform.Now(), run.I("id"))
		if err == nil && n == 0 {
			err = fail("This run is not on its way.")
		}
		return "Paused. A page that was already asked for is still stored.", err
	})
	act("resume", func(c *ctx, run, r Row) (string, error) {
		n, err := s.DB.Changed("UPDATE runs SET state='running', message='', updated_at=? WHERE id=? AND state='paused'", platform.Now(), run.I("id"))
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "", fail("Only a paused run can go on.")
		}
		s.kick(run.I("id"), r)
		return "The run goes on where it stopped.", nil
	})
	act("stop", func(c *ctx, run, r Row) (string, error) {
		n, err := s.DB.Changed("UPDATE runs SET state='stopped', message='Stopped by a person.', wake_at=0, ended_at=?1, updated_at=?1 WHERE id=?2 AND state IN ('running','waiting','paused')", platform.Now(), run.I("id"))
		if err == nil && n == 0 {
			err = fail("This run has already ended.")
		}
		return "Stopped. This table is incomplete, so it cannot be accepted.", err
	})
	act("accept", func(c *ctx, run, r Row) (string, error) {
		if run.S("state") == "broken" && c.F("sure") != "1" {
			return "", fail("A rule found nothing in this run. Repair the route, or tick the box to accept the table anyway.")
		}
		return "This table counts now.", s.accept(run.I("id"), c.User.S("name"), "reviewed")
	})
	act("reject", func(c *ctx, run, r Row) (string, error) {
		n, err := s.DB.Changed("UPDATE runs SET review='rejected', reviewer=?, reviewed_at=? WHERE id=? AND review='open'", c.User.S("name"), platform.Now(), run.I("id"))
		if err == nil && n == 0 {
			err = fail("This table is not waiting for a review.")
		}
		return "Rejected. The earlier table still counts.", err
	})
	s.Member("POST /app/walks/{id}/rows/{row}", "editor", func(c *ctx) error {
		run, _, err := s.run(c, c.ID("id"))
		if err != nil {
			return err
		}
		if run.S("review") != "open" {
			return fail("Entries can only be taken out before the review ends.")
		}
		from, to, why := "keep", "held", "taken out by "+c.User.S("name")
		if c.F("do") == "back" {
			from, to, why = "held", "keep", ""
		}
		if n, err := s.DB.Changed("UPDATE run_rows SET state=?, why=? WHERE id=? AND run_id=? AND state=?", to, why, c.ID("row"), run.I("id"), from); err != nil || n == 0 {
			return either(err, platform.ErrNotFound)
		}
		return c.Go("/app/walks/"+run.S("id")+"?show="+platform.Slug(c.F("show")), "")
	})
}
