package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/page"
	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/platform"
	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/visit"
)

// start creates a run and lets a worker walk it.
func (s *service) start(r Row, uid int64, cause string) (int64, error) {
	id, err := s.prepare(r, uid, cause)
	if err == nil {
		s.kick(id, r)
	}
	return id, err
}

// prepare creates a run. A route has one open run at a time.
func (s *service) prepare(r Row, uid int64, cause string) (int64, error) {
	if r.S("state") != "ready" {
		return 0, fail("Finish drawing this route first: check the steps and confirm them.")
	}
	sp := parseSpec(r.S("spec"))
	if err := sp.check(); err != nil {
		return 0, err
	}
	now := platform.Now()
	var id int64
	err := s.tx(func(x *sql.Tx) error {
		q, err := x.Exec("INSERT INTO runs(workspace_id,route_id,user_id,cause,state,spec,rev,before_run,created_at,updated_at) SELECT ?1,?2,?3,?4,'running',?5,?6,?7,?8,?8 WHERE NOT EXISTS(SELECT 1 FROM runs WHERE route_id=?2 AND state IN ('running','waiting','paused'))", r.I("workspace_id"), r.I("id"), uid, cause, r.S("spec"), r.I("rev"), r.I("accepted_run"), now)
		if err != nil {
			return err
		}
		if n, _ := q.RowsAffected(); n == 0 {
			return fail("This route is already on its way. Open the run to pause or stop it.")
		}
		id, _ = q.LastInsertId()
		for _, u := range sp.Start {
			if _, err := x.Exec("INSERT OR IGNORE INTO run_pages(workspace_id,run_id,kind,url) VALUES(?,?,'list',?)", r.I("workspace_id"), id, u); err != nil {
				return err
			}
		}
		return nil
	})
	return id, err
}

// kick lets a worker walk a run. The lock belongs to the route: when somebody presses pause and then resume
// while a request is still out, the second worker waits until the first one has stored its page.
func (s *service) kick(id int64, r Row) {
	guard("run", func() {
		v, _ := s.busy.LoadOrStore(r.I("id"), &sync.Mutex{})
		lock := v.(*sync.Mutex)
		lock.Lock()
		defer lock.Unlock()
		s.walk(s.stop, id)
	}, func() { s.halt(id, "paused", "Something went wrong. The error was logged.", 0) })
}

func (s *service) halt(id int64, state, msg string, wake int64) {
	_, _ = s.DB.Run("UPDATE run_pages SET state='todo' WHERE run_id=? AND state='asking'", id)
	_, _ = s.DB.Run("UPDATE runs SET state=?, message=?, wake_at=?, updated_at=? WHERE id=? AND state='running'", state, msg, wake, platform.Now(), id)
	s.tellRun(id)
}

func (s *service) tellRun(id int64) {
	r, _ := s.DB.One("SELECT r.*, n.state AS run_state, n.id AS run_id FROM runs n JOIN routes r ON r.id=n.route_id WHERE n.id=?", id)
	if r != nil {
		s.tell(r, "run", Row{"id": id, "state": r["run_state"]})
	}
}

// walk visits one page after the other until the run is done, paused, stopped or has to wait.
func (s *service) walk(c context.Context, id int64) {
	for {
		if c.Err() != nil {
			return // the next start of the server continues here
		}
		run, err := s.DB.One("SELECT n.*, r.name, r.private, r.trust, r.accepted_run, r.user_id AS route_owner FROM runs n JOIN routes r ON r.id=n.route_id WHERE n.id=?", id)
		if err != nil || run == nil || run.S("state") != "running" {
			return
		}
		sp := parseSpec(run.S("spec"))
		p, err := s.DB.One("SELECT * FROM run_pages WHERE run_id=? AND state='todo' ORDER BY id LIMIT 1", id)
		if err != nil {
			slog.Error("run", "id", id, "err", err)
			return
		}
		if p == nil {
			if err := s.finish(run, sp); err != nil {
				slog.Error("finish run", "id", id, "err", err)
				s.halt(id, "paused", "The table could not be stored. The error was logged.", 0)
			}
			return
		}
		pid := p.I("id")
		if _, err := s.DB.Run("UPDATE run_pages SET state='asking', paid=1, at=? WHERE id=?", platform.Now(), pid); err != nil {
			return
		}
		if !p.B("paid") { // a page is paid once, however often it has to be asked
			if err := s.Spend(run.I("workspace_id"), "pages", 1); err != nil {
				_, _ = s.DB.Run("UPDATE run_pages SET paid=0 WHERE id=?", pid)
				msg := "The run could not continue."
				var ue platform.UserError
				if errors.As(err, &ue) {
					msg = ue.Error()
				}
				s.halt(id, "paused", msg, 0)
				return
			}
		}
		pg, err := s.visitor.Get(c, s.ask(run.I("workspace_id"), p.S("url")))
		if err != nil {
			var pr *visit.Problem
			if c.Err() != nil {
				return
			}
			if !errors.As(err, &pr) {
				slog.Error("visit", "run", id, "err", err)
				pr = &visit.Problem{Kind: visit.Trouble, Text: "The page could not be fetched."}
			}
			if s.missed(run, sp, p, pr) {
				return
			}
			continue
		}
		if err := s.store(run, sp, p, pg); err != nil {
			slog.Error("store page", "run", id, "err", err)
			s.halt(id, "paused", "A page could not be stored. The error was logged.", 0)
			return
		}
		s.tellRun(id)
	}
}

// missed deals with a page that did not come. It reports whether the walk ends here.
func (s *service) missed(r Row, sp Spec, p Row, pr *visit.Problem) bool {
	id, pid, now := r.I("id"), p.I("id"), s.now()
	if pr.Kind == visit.Wait {
		until := pr.Until
		if until.IsZero() {
			until = now.Add(time.Minute)
		}
		if until.Sub(now) < 7*24*time.Hour {
			s.halt(id, "waiting", pr.Text, max(until.Unix(), now.Unix()+1))
			return true
		}
		pr.Text += " The break is longer than a week."
	}
	if pr.Kind == visit.Trouble && p.I("tries") < 2 {
		_, _ = s.DB.Run("UPDATE run_pages SET tries=tries+1 WHERE id=?", pid)
		s.halt(id, "waiting", pr.Text+" Another try follows.", now.Add(s.again(p.I("tries"))).Unix())
		return true
	}
	_, _ = s.DB.Run("UPDATE run_pages SET state='failed', note=? WHERE id=?", pr.Text, pid)
	if p.S("kind") == "inner" {
		list, _ := s.joinRows(r.I("workspace_id"), sp)
		_ = s.tx(func(x *sql.Tx) error {
			rs, err := rowsOf(x, "SELECT * FROM run_rows WHERE inner_id=? AND state='open'", pid)
			if err != nil {
				return err
			}
			for _, w := range rs {
				if _, err := s.settle(x, id, sp, w.I("id"), parseCells(w.S("cells")), list); err != nil {
					return err
				}
			}
			return nil
		})
	}
	s.tellRun(id)
	return false
}

func (s *service) again(tries int64) time.Duration {
	if s.rules().Pause < time.Second { // test installations
		return time.Second
	}
	return time.Minute << (2 * tries)
}

func parseCells(s string) map[string]Cell {
	m := map[string]Cell{}
	_ = json.Unmarshal([]byte(s), &m)
	return m
}

func rowsOf(x *sql.Tx, q string, args ...any) ([]Row, error) {
	rs, err := x.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	cols, _ := rs.Columns()
	out := []Row{}
	for rs.Next() {
		vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := Row{}
		for i, c := range cols {
			r[c] = vals[i]
		}
		out = append(out, r)
	}
	return out, rs.Err()
}

func (s *service) parse(pg *visit.Page) (*page.Doc, string, error) {
	s.reading <- struct{}{}
	defer func() { <-s.reading }()
	text := page.Decode(pg.Body, pg.Type)
	d, err := page.Parse(text, pg.Final)
	return d, text, err
}

// store keeps everything from one page in one step, so a page is either collected completely or not at all.
func (s *service) store(run Row, sp Spec, p Row, pg *visit.Page) error {
	d, text, err := s.parse(pg)
	id, pid, ws := run.I("id"), p.I("id"), run.I("workspace_id")
	if err != nil {
		_, e := s.DB.Run("UPDATE run_pages SET state='failed', note='The page is not readable HTML.' WHERE id=?", pid)
		return e
	}
	packed := pack([]byte(text))
	list, _ := s.joinRows(ws, sp)
	return s.tx(func(x *sql.Tx) error {
		var state string
		if err := x.QueryRow("SELECT state FROM runs WHERE id=?", id).Scan(&state); err != nil {
			return err
		}
		if state != "running" && state != "paused" { // stopped in the meantime
			_, err := x.Exec("UPDATE run_pages SET state='skipped', note='The run was stopped.' WHERE id=?", pid)
			return err
		}
		q, err := x.Exec("INSERT INTO copies(workspace_id,route_id,run_id,kind,url,title,body,size,skipped,at) VALUES(?,?,?,?,?,?,?,?,?,?)", ws, run.I("route_id"), id, p.S("kind"), pg.Final, d.Title, packed, len(text), pg.Skipped, pg.At.Unix())
		if err != nil {
			return err
		}
		copyID, _ := q.LastInsertId()
		note := ""
		if d.NeedsScript() {
			note = "This page builds itself with JavaScript. What the site sends to a reader without it is almost empty."
		}
		if d.Cut {
			note = "The page is longer than Wayleave reads. The end is missing."
		}
		found := 0
		if p.S("kind") == "inner" {
			rs, err := rowsOf(x, "SELECT * FROM run_rows WHERE inner_id=? AND state='open'", pid)
			if err != nil {
				return err
			}
			for _, w := range rs {
				cells := parseCells(w.S("cells"))
				for k, v := range sp.readInner(d) {
					if v.V != "" || v.Raw != "" {
						v.P = pid
						found++
					}
					cells[k] = v
				}
				ended, err := s.settle(x, id, sp, w.I("id"), cells, list)
				if err != nil {
					return err
				}
				if ended {
					break
				}
			}
		} else if found, err = s.storeList(x, run, sp, p, d, list); err != nil {
			return err
		}
		_, err = x.Exec("UPDATE run_pages SET state='done', final=?1, found=?2, note=?3, copy_id=?4, at=?5 WHERE id=?6 AND state='asking'", pg.Final, found, note, copyID, pg.At.Unix(), pid)
		return err
	})
}

func (s *service) storeList(x *sql.Tx, run Row, sp Spec, p Row, d *page.Doc, list *ownList) (int, error) {
	id, ws, pid := run.I("id"), run.I("workspace_id"), p.I("id")
	var have, pages int
	if err := x.QueryRow("SELECT (SELECT COUNT(*) FROM run_rows WHERE run_id=?1), (SELECT COUNT(*) FROM run_pages WHERE run_id=?1 AND kind='list')", id).Scan(&have, &pages); err != nil {
		return 0, err
	}
	got := sp.readList(d)
	fresh := 0
	for _, e := range got.entries {
		if have >= sp.Max {
			_, err := x.Exec("UPDATE runs SET ended='max' WHERE id=?", id)
			return len(got.entries), err
		}
		for k, v := range e.cells {
			if v != (Cell{}) {
				v.P = pid
				e.cells[k] = v
			}
		}
		inner := int64(0)
		if sp.Follow != "" && sp.has("inner") && e.link != "" {
			if u, err := s.visitor.Clean(e.link); err == nil {
				if _, err := x.Exec("INSERT OR IGNORE INTO run_pages(workspace_id,run_id,kind,url,depth) VALUES(?,?,'inner',?,?)", ws, id, u.String(), p.I("depth")); err != nil {
					return 0, err
				}
				if err := x.QueryRow("SELECT id FROM run_pages WHERE run_id=? AND kind='inner' AND url=?", id, u.String()).Scan(&inner); err != nil {
					return 0, err
				}
			}
		}
		b, _ := json.Marshal(e.cells)
		q, err := x.Exec("INSERT OR IGNORE INTO run_rows(workspace_id,run_id,page_id,inner_id,ident,state,cells,near) VALUES(?,?,?,?,?,'open',?,?)", ws, id, pid, inner, ident(sp, e.cells, e.link), string(b), e.near)
		if err != nil {
			return 0, err
		}
		if n, _ := q.RowsAffected(); n == 0 {
			continue // the same entry again
		}
		rowID, _ := q.LastInsertId()
		have++
		fresh++
		if inner == 0 {
			ended, err := s.settle(x, id, sp, rowID, e.cells, list)
			if err != nil || ended {
				return len(got.entries), err
			}
		}
	}
	if got.next != "" && fresh > 0 && p.I("depth") < int64(sp.Pages) && pages < maxPages*len(sp.Start) {
		if u, err := s.visitor.Clean(got.next); err == nil {
			// an address that was visited before is ignored here, which ends every circle
			if _, err := x.Exec("INSERT OR IGNORE INTO run_pages(workspace_id,run_id,kind,url,depth) VALUES(?,?,'list',?,?)", ws, id, u.String(), p.I("depth")+1); err != nil {
				return 0, err
			}
		}
	} else if got.next != "" && fresh > 0 && sp.Next != "" {
		if _, err := x.Exec("UPDATE runs SET ended='pages' WHERE id=? AND ended=''", id); err != nil {
			return 0, err
		}
	}
	return len(got.entries), nil
}

// ident tells entries apart: by the chosen column, else by the address of the entry, else by all values.
func ident(sp Spec, cells map[string]Cell, link string) string {
	if v := page.Fold(cells[sp.Key].V); v != "" {
		return "k:" + v
	}
	if link != "" {
		return "l:" + link
	}
	all := []string{}
	for _, c := range sp.Cols {
		all = append(all, page.Fold(cells[c.ID].V))
	}
	return "h:" + platform.Hash(strings.Join(all, "\x00"))
}

// settle finishes one entry: own list, conditions, stop. It reports whether the route ends here.
func (s *service) settle(x *sql.Tx, id int64, sp Spec, rowID int64, cells map[string]Cell, list *ownList) (bool, error) {
	state, why := "keep", ""
	if sp.Key != "" && cells[sp.Key].V != "" {
		if c := sp.col(sp.Key); c != nil && c.From == "inner" { // only now is it known which entry this is
			q, err := x.Exec("UPDATE OR IGNORE run_rows SET ident=? WHERE id=?", ident(sp, cells, ""), rowID)
			if err != nil {
				return false, err
			}
			if n, _ := q.RowsAffected(); n == 0 {
				state, why = "out", "the same entry again"
			}
		}
	}
	if sp.Join != nil && state == "keep" {
		m, ok := list.find(cells[sp.Join.Col].V)
		switch {
		case list == nil:
			why = "the own list is missing"
		case sp.Join.Mode == "only" && !ok:
			state, why = "out", "not in the own list"
		case sp.Join.Mode == "without" && ok:
			state, why = "out", "in the own list"
		}
		for i, k := range sp.Join.Add {
			if v := m[k]; ok && v != "" {
				cells[fmt.Sprintf("j%d", i)] = Cell{V: v, At: "own list"}
			}
		}
	}
	for _, f := range sp.Filter {
		if co := sp.col(f.Col); state == "keep" && co != nil && !f.holds(co, cells[f.Col]) {
			state, why = "out", "left out: needs "+f.words(sp)
		}
	}
	stopped := false
	if sp.Stop != nil {
		if co := sp.col(sp.Stop.Col); co != nil && sp.Stop.holds(co, cells[sp.Stop.Col]) {
			state, why, stopped = "out", "the route ends here: "+sp.Stop.words(sp), true
		}
	}
	b, _ := json.Marshal(cells)
	if _, err := x.Exec("UPDATE run_rows SET state=?, why=?, cells=? WHERE id=?", state, why, string(b), rowID); err != nil {
		return false, err
	}
	if !stopped {
		return false, nil
	}
	for _, q := range []string{"UPDATE run_rows SET state='out', why='after the end of the route' WHERE run_id=?1 AND id>?2", "UPDATE run_pages SET state='skipped', note='after the end of the route' WHERE run_id=?1 AND state='todo' AND NOT EXISTS(SELECT 1 FROM run_rows w WHERE w.inner_id=run_pages.id AND w.state='open' AND w.id<?2)", "UPDATE runs SET ended='stop' WHERE id=?1 AND ?2>0"} {
		if _, err := x.Exec(q, id, rowID); err != nil {
			return false, err
		}
	}
	return true, nil
}

// finish compares the table with the one that counts, looks for rules that stopped working and asks for a review.
func (s *service) finish(run Row, sp Spec) error {
	id := run.I("id")
	pages, err := s.DB.All("SELECT * FROM run_pages WHERE run_id=? ORDER BY id", id)
	if err != nil {
		return err
	}
	rows, err := s.DB.All("SELECT * FROM run_rows WHERE run_id=? ORDER BY id", id)
	if err != nil {
		return err
	}
	notes, broken := []string{}, []string{}
	listOK, failed, script, entries, innerOK := 0, 0, false, int64(0), 0
	first := ""
	for _, p := range pages {
		switch p.S("state") {
		case "done":
			if p.S("kind") == "list" {
				listOK++
				entries += p.I("found")
				if p.I("found") == 0 && p.I("depth") > 1 {
					notes = append(notes, fmt.Sprintf("List page %d had no entries.", p.I("depth")))
				}
			} else {
				innerOK++
			}
			if strings.Contains(p.S("note"), "JavaScript") {
				script = true
			} else if p.S("note") != "" {
				notes = append(notes, p.S("note"))
			}
		case "failed":
			failed++
			if first == "" {
				first = p.S("note")
			}
		}
	}
	state, msg := "done", ""
	switch {
	case listOK == 0:
		state, msg = "failed", first
	case entries == 0 && !sp.EmptyOK:
		state, msg = "broken", "The page has changed: the rule for the entries finds nothing any more."
		if sp.Entries == "" {
			msg = "The page has changed: none of the rules finds anything."
		}
		broken = append(broken, "entries")
	default:
		for _, c := range sp.Cols {
			filled, all := 0, 0
			for _, r := range rows {
				if c.From == "inner" && r.I("inner_id") == 0 {
					continue
				}
				all++
				if cl := parseCells(r.S("cells"))[c.ID]; cl.V != "" || cl.Raw != "" {
					filled++
				}
			}
			switch {
			case c.Seen == 0 || all == 0 || c.From == "inner" && innerOK == 0:
			case filled == 0:
				broken = append(broken, c.ID)
				msg = "The page has changed: the rule for “" + c.Name + "” finds nothing any more."
				state = "broken"
			case all >= 4 && filled*100/all < c.Seen/2:
				notes = append(notes, fmt.Sprintf("“%s” is filled in %d of %d entries. When the route was drawn it was %d percent.", c.Name, filled, all, c.Seen))
			}
		}
		if len(broken) > 1 {
			msg = fmt.Sprintf("The page has changed: the rules for %d columns find nothing any more.", len(broken))
		}
		if entries > 0 && innerOK == 0 && sp.Follow != "" && sp.has("inner") {
			any := slices.ContainsFunc(pages, func(p Row) bool { return p.S("kind") == "inner" })
			if !any {
				state, msg = "broken", "The page has changed: the link to the page of an entry is not found any more."
				broken = append(broken, "follow")
			}
		}
	}
	if script && state != "done" {
		msg += " It builds itself with JavaScript, and Wayleave reads only what the site sends."
	}
	if failed > 0 && state != "failed" {
		notes = append(notes, fmt.Sprintf("%d of %d pages could not be read. The first reason: %s", failed, len(pages), first))
	}
	switch run.S("ended") {
	case "max":
		notes = append(notes, fmt.Sprintf("The run stopped at the limit of %d entries.", sp.Max))
	case "pages":
		notes = append(notes, fmt.Sprintf("The list goes on after %d pages. That is the limit of this route.", sp.Pages))
	}
	asks := 0
	for _, r := range rows {
		if r.S("state") == "keep" {
			for _, cl := range parseCells(r.S("cells")) {
				if cl.Ask != "" {
					asks++
				}
			}
		}
	}
	if asks > 0 {
		notes = append(notes, fmt.Sprintf("%d values need a look. They are marked in the table.", asks))
	}
	if sp.Join != nil {
		if l, _ := s.joinRows(run.I("workspace_id"), sp); l == nil {
			notes = append(notes, "The own list of this route does not exist any more, so nothing was added from it.")
		}
	}
	complete := failed == 0 && state == "done" && run.S("ended") != "max" && run.S("ended") != "pages"
	d := s.compare(sp, rows, run.I("accepted_run"), complete)
	noteText, _ := json.Marshal(notes)
	gone, _ := json.Marshal(d.gone)
	now := platform.Now()
	review := ""
	if state == "done" || state == "broken" {
		review = "open"
	}
	done := false
	err = s.tx(func(x *sql.Tx) error {
		q, err := x.Exec("UPDATE runs SET state=?, message=?, broken=?, notes=?, review=?, before_run=?, gone=?, n_new=?, n_changed=?, n_same=?, n_gone=?, ended=CASE ended WHEN '' THEN 'end' ELSE ended END, ended_at=?, updated_at=? WHERE id=? AND state='running'", state, msg, strings.Join(broken, ","), string(noteText), review, run.I("accepted_run"), string(gone), d.fresh, d.changed, d.same, d.lost, now, now, id)
		if err != nil {
			return err
		}
		if n, _ := q.RowsAffected(); n == 0 {
			return nil // paused in this very moment: the next worker comes here again
		}
		done = true
		for _, u := range d.marks {
			if _, err := x.Exec("UPDATE run_rows SET diff=?, old=? WHERE id=?", u.diff, u.old, u.id); err != nil {
				return err
			}
		}
		trouble, br := "", ""
		if state != "done" {
			trouble, br = msg, strings.Join(broken, ",")
		}
		_, err = x.Exec("UPDATE routes SET trouble=?, broken=? WHERE id=?", trouble, br, run.I("route_id"))
		return err
	})
	if err != nil || !done {
		return err
	}
	href := "/app/walks/" + run.S("id")
	total := d.fresh + d.changed + d.same
	moved := 0
	if total > 0 {
		moved = (d.fresh + d.changed + max(d.lost, 0)) * 100 / total
	}
	switch {
	case state != "done":
		s.Notify(run.I("route_owner"), run.S("name")+": "+msg, href)
	case run.I("trust") >= 0 && run.I("accepted_run") > 0 && len(notes) == 0 && total > 0 && moved <= int(run.I("trust")):
		_ = s.accept(id, "Accepted by itself", fmt.Sprintf("%d percent moved, the limit is %d", moved, run.I("trust")))
	case run.S("cause") != "person":
		s.Notify(run.I("route_owner"), run.S("name")+": a new table waits for your review", href)
	}
	s.tellRun(id)
	return nil
}

type mark struct {
	id        int64
	diff, old string
}

type difference struct {
	fresh, changed, same, lost int
	marks                      []mark
	gone                       []Row
}

// compare looks at the entries of the table that counts. Entries are only called gone after a complete run.
func (s *service) compare(sp Spec, rows []Row, before int64, complete bool) difference {
	d := difference{lost: -1, gone: []Row{}}
	old := map[string]Row{}
	order := []string{}
	var was Spec
	if before > 0 {
		if b, _ := s.DB.One("SELECT spec FROM runs WHERE id=?", before); b != nil {
			was = parseSpec(b.S("spec"))
			rs, _ := s.DB.All("SELECT * FROM run_rows WHERE run_id=? AND state='keep' ORDER BY id", before)
			for _, r := range rs {
				old[r.S("ident")] = r
				order = append(order, r.S("ident"))
			}
		} else {
			before = 0
		}
	}
	seen := map[string]bool{}
	for _, r := range rows {
		seen[r.S("ident")] = true
		if r.S("state") != "keep" {
			continue
		}
		if before == 0 {
			d.fresh++
			continue
		}
		o, ok := old[r.S("ident")]
		if !ok {
			d.fresh++
			d.marks = append(d.marks, mark{r.I("id"), "new", "{}"})
			continue
		}
		a, b, diff := parseCells(o.S("cells")), parseCells(r.S("cells")), map[string]string{}
		for _, c := range sp.Cols {
			if was.col(c.ID) != nil && page.Fold(a[c.ID].V) != page.Fold(b[c.ID].V) {
				diff[c.ID] = a[c.ID].V
			}
		}
		if len(diff) == 0 {
			d.same++
			d.marks = append(d.marks, mark{r.I("id"), "same", "{}"})
			continue
		}
		d.changed++
		t, _ := json.Marshal(diff)
		d.marks = append(d.marks, mark{r.I("id"), "changed", string(t)})
	}
	if before > 0 && complete {
		d.lost = 0
		for _, k := range order {
			if !seen[k] {
				d.lost++
				if len(d.gone) < 200 {
					d.gone = append(d.gone, Row{"cells": parseCells(old[k].S("cells"))})
				}
			}
		}
	}
	return d
}

// accept makes a table the one that counts.
func (s *service) accept(id int64, who, detail string) error {
	run, err := s.DB.One("SELECT * FROM runs WHERE id=?", id)
	if err != nil || run == nil {
		return either(err, platform.ErrNotFound)
	}
	now := platform.Now()
	err = s.tx(func(x *sql.Tx) error {
		q, err := x.Exec("UPDATE runs SET review='accepted', reviewer=?, reviewed_at=? WHERE id=? AND review IN ('open','rejected') AND state IN ('done','broken') AND NOT EXISTS(SELECT 1 FROM routes r WHERE r.id=runs.route_id AND r.accepted_run>runs.id)", who, now, id)
		if err != nil {
			return err
		}
		if n, _ := q.RowsAffected(); n == 0 {
			return fail("This table cannot be accepted: it is not finished, it counts already, or a newer one counts.")
		}
		if _, err := x.Exec("UPDATE routes SET accepted_run=?, trouble='', broken='' WHERE id=?", id, run.I("route_id")); err != nil {
			return err
		}
		_, err = x.Exec("INSERT OR IGNORE INTO deliveries(workspace_id,route_id,run_id,next_at,created_at) SELECT workspace_id,id,?,0,? FROM routes WHERE id=? AND hook_url<>''", id, now, run.I("route_id"))
		return err
	})
	if err != nil {
		return err
	}
	_, _ = s.DB.Insert("audit", Row{"workspace_id": run.I("workspace_id"), "user_id": 0, "action": "table.accept", "detail": "run " + run.S("id") + ", " + who + ", " + detail, "created_at": now})
	return nil
}

// wakeUp continues after a restart. A page that was asked for but not stored is asked again without paying again.
func (s *service) wakeUp() {
	_, _ = s.DB.Run("UPDATE run_pages SET state='todo' WHERE state='asking'")
	_, _ = s.DB.Run("UPDATE deliveries SET state='queued' WHERE state='sending'")
	rs, _ := s.DB.All("SELECT n.id AS run, r.* FROM runs n JOIN routes r ON r.id=n.route_id WHERE n.state='running'")
	for _, r := range rs {
		s.kick(r.I("run"), r)
	}
}

// tick wakes waiting runs and starts planned ones.
func (s *service) tick(context.Context) {
	now := s.now()
	rs, _ := s.DB.All("SELECT n.id AS run, r.* FROM runs n JOIN routes r ON r.id=n.route_id WHERE n.state='waiting' AND n.wake_at<=? LIMIT 100", now.Unix())
	for _, r := range rs {
		if n, err := s.DB.Changed("UPDATE runs SET state='running', message='', wake_at=0 WHERE id=? AND state='waiting'", r.I("run")); err == nil && n == 1 {
			s.kick(r.I("run"), r)
		}
	}
	rs, _ = s.DB.All("SELECT r.*, w.status AS ws_status, u.timezone, u.status AS user_status, m.role FROM routes r JOIN workspaces w ON w.id=r.workspace_id LEFT JOIN users u ON u.id=r.user_id LEFT JOIN members m ON m.user_id=r.user_id AND m.workspace_id=r.workspace_id WHERE r.next_at>0 AND r.next_at<=? LIMIT 100", now.Unix())
	for _, r := range rs {
		next := following(r.S("every"), r.S("clock"), r.I("day"), r.S("timezone"), now)
		if role := r.S("role"); role == "" || role == "viewer" || r.S("user_status") != "active" {
			_, _ = s.DB.Run("UPDATE routes SET next_at=0, every='', trouble='The plan ended because the person who made this route left or may not edit any more.' WHERE id=?", r.I("id"))
			continue
		}
		if n, err := s.DB.Changed("UPDATE routes SET next_at=? WHERE id=? AND next_at=?", next, r.I("id"), r.I("next_at")); err != nil || n == 0 || r.S("ws_status") != "active" {
			continue
		}
		if _, err := s.start(r, r.I("user_id"), "plan"); err != nil {
			var ue platform.UserError
			if errors.As(err, &ue) {
				s.Notify(r.I("user_id"), r.S("name")+" did not start: "+ue.Error(), "/app/routes/"+r.S("id"))
			}
		}
	}
}

// following is the next planned time after now, on the clock of the person.
func following(every, clock string, day int64, zone string, now time.Time) int64 {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	at, err := time.Parse("15:04", clock)
	if err != nil {
		return 0
	}
	n := now.In(loc)
	if every == "6h" {
		t := time.Date(n.Year(), n.Month(), n.Day(), at.Hour()%6, at.Minute(), 0, 0, loc)
		for !t.After(now) {
			t = t.Add(6 * time.Hour)
		}
		return t.Unix()
	}
	for i := range 40 {
		t := time.Date(n.Year(), n.Month(), n.Day()+i, at.Hour(), at.Minute(), 0, 0, loc)
		if !t.After(now) {
			continue
		}
		last := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, loc).Day()
		switch every {
		case "day":
			return t.Unix()
		case "weekday":
			if t.Weekday() != time.Saturday && t.Weekday() != time.Sunday {
				return t.Unix()
			}
		case "week":
			if int64((t.Weekday()+6)%7)+1 == day {
				return t.Unix()
			}
		case "month":
			if int64(t.Day()) == min(max(day, 1), int64(last)) {
				return t.Unix()
			}
		default:
			return 0
		}
	}
	return 0
}

// sweep removes what is not needed any more: old runs, and old page copies.
func (s *service) sweep(context.Context) {
	for _, q := range []string{
		`DELETE FROM runs WHERE state NOT IN ('running','waiting','paused') AND id NOT IN (SELECT accepted_run FROM routes) AND id NOT IN (SELECT before_run FROM runs WHERE review='open') AND (SELECT COUNT(*) FROM runs o WHERE o.route_id=runs.route_id AND o.id>runs.id)>=20`,
		`DELETE FROM copies WHERE run_id>0 AND drawing=0 AND run_id NOT IN (SELECT id FROM runs WHERE state IN ('running','waiting','paused')) AND (SELECT COUNT(*) FROM runs o WHERE o.route_id=copies.route_id AND o.id>copies.run_id)>=3`,
		`DELETE FROM copies WHERE at<unixepoch()-30*86400 AND drawing=0`,
		`DELETE FROM deliveries WHERE created_at<unixepoch()-60*86400 AND state IN ('sent','failed')`,
	} {
		if _, err := s.DB.Exec(q); err != nil {
			slog.Error("sweep", "err", err)
		}
	}
}
