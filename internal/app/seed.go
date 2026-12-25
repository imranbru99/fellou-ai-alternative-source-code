package app

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/page"
	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/platform"
	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/visit"
)

// Seed fills the demo workspace. Its tables are collected from the practice sites by the same code that visits real ones.
func Seed(a *platform.App, ws, owner int64) error {
	s := seeder
	now := time.Now()
	ago := func(d time.Duration) int64 { return now.Add(-d).Unix() }
	who := func(n string) int64 { return a.DB.Int("SELECT id FROM users WHERE email=?", n+"@demo.test") }
	list, err := a.DB.Insert("lists", Row{"workspace_id": ws, "created_by": owner, "name": "Our beds", "note": "Where each packet goes this spring", "body": "Name,Bed\nBlack kale,North 1\nWinter leek,North 2\nSugar pea,South 4\nBroad bean,South 4\n\"Carrot, early\",East 1\nParsnip,East 2\nRocket,Cold frame\n\"Tomato, plum\",Glasshouse\n\"Cucumber, short\",Glasshouse", "created_at": ago(220 * time.Hour)})
	if err != nil {
		return err
	}
	if _, err := a.DB.Insert("sites", Row{"workspace_id": ws, "created_by": owner, "host": seeds, "pause": 5, "day_limit": 200, "note": "Elena read the terms: prices may be collected for our own planning, not published.", "created_at": ago(220 * time.Hour)}); err != nil {
		return err
	}
	if _, err := a.DB.Insert("sites", Row{"workspace_id": ws, "created_by": who("editor"), "host": hall, "pause": 0, "day_limit": 20, "note": "The programme may be shown with a link to the house. Agreed by e-mail.", "created_at": ago(190 * time.Hour)}); err != nil {
		return err
	}
	shop := seedSpec()
	shop.Join = &Join{List: list, Col: "c1", With: "Name", Mode: "add", Add: []string{"Bed"}}
	add := func(uid int64, name, note string, sp Spec, private bool, state string, age time.Duration, old int) (Row, error) {
		if err := sp.check(); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		n := "Olivia Owner"
		if uid != owner {
			n = "Elena Editor"
		}
		id, err := a.DB.Insert("routes", Row{"workspace_id": ws, "user_id": uid, "private": private, "name": name, "note": note, "site": siteOf(sp.Start[0]), "state": state, "spec": sp.text(), "terms_by": n, "terms_at": ago(age), "created_at": ago(age), "updated_at": ago(age)})
		if err != nil {
			return nil, err
		}
		c := visit.Still(asEdition(context.Background(), old))
		get := func(kind, address string) (*page.Doc, error) {
			pg, err := s.visitor.Get(c, visit.Ask{URL: address})
			if err != nil {
				return nil, err
			}
			d, text, err := s.parse(pg)
			if err != nil {
				return nil, err
			}
			pg.At = now.Add(-age)
			return d, s.tx(func(x *sql.Tx) error { _, err := s.keepCopy(x, ws, id, kind, pg, d, text); return err })
		}
		d, err := get("list", sp.Start[0])
		if err != nil {
			return nil, err
		}
		if sp.Follow != "" {
			for _, e := range sp.readList(d).entries[:2] {
				if _, err := get("inner", e.link); err != nil {
					return nil, err
				}
			}
		}
		return a.DB.One("SELECT * FROM routes WHERE id=?", id)
	}
	walk := func(r Row, uid int64, cause string, old int, age time.Duration, accept string) error {
		r, err := a.DB.One("SELECT * FROM routes WHERE id=?", r.I("id"))
		if err != nil {
			return err
		}
		id, err := s.prepare(r, uid, cause)
		if err != nil {
			return err
		}
		s.walk(visit.Still(asEdition(s.stop, old)), id)
		at := ago(age)
		for _, q := range []string{"UPDATE runs SET created_at=?1, updated_at=?1+(SELECT COUNT(*) FROM run_pages p WHERE p.run_id=runs.id)*3, ended_at=?1+(SELECT COUNT(*) FROM run_pages p WHERE p.run_id=runs.id)*3 WHERE id=?2", "UPDATE run_pages SET at=?1+3*(id-(SELECT MIN(id) FROM run_pages o WHERE o.run_id=?2)) WHERE run_id=?2", "UPDATE copies SET at=COALESCE((SELECT p.at FROM run_pages p WHERE p.copy_id=copies.id),?1) WHERE run_id=?2"} {
			if _, err := a.DB.Run(q, at, id); err != nil {
				return err
			}
		}
		if accept == "" {
			return nil
		}
		if err := s.accept(id, accept, "demo"); err != nil {
			return err
		}
		if _, err = a.DB.Run("UPDATE audit SET created_at=? WHERE action='table.accept' AND detail LIKE ?", at+900, fmt.Sprintf("run %d,%%", id)); err != nil {
			return err
		}
		_, err = a.DB.Run("UPDATE runs SET reviewed_at=? WHERE id=?", at+900, id)
		return err
	}
	seedsRoute, err := add(owner, "Seed prices for spring", "For the order in January. Beds come from our own list.", shop, false, "ready", 200*time.Hour, 1)
	if err != nil {
		return err
	}
	kanal, err := add(who("editor"), "Kanalhaus programme", "For the events page of the allotment newsletter.", hallSpec(), false, "ready", 190*time.Hour, 1)
	if err != nil {
		return err
	}
	board, err := add(owner, "Harbour notices", "", boardSpec(), false, "ready", 180*time.Hour, 1)
	if err != nil {
		return err
	}
	draft := Spec{Start: []string{"https://" + seeds + "/seeds"}, Entries: "article.packet", Next: `a[rel="next"]`, Pages: 5, Max: 200, LastID: 2, Cols: []Col{{ID: "c1", Name: "Name", From: "entry", Rule: "h2 a", Take: "text", Kind: "text", Seen: 100}, {ID: "c2", Name: "Latin name", From: "entry", Rule: "p.latin", Take: "text", Kind: "text", Seen: 100}}}
	if _, err := add(who("editor"), "Latin names, for the labels", "", draft, true, "draft", 20*time.Hour, 0); err != nil {
		return err
	}
	for _, w := range []struct {
		r      Row
		uid    int64
		cause  string
		old    int
		age    time.Duration
		accept string
	}{
		{seedsRoute, owner, "person", 1, 170 * time.Hour, "Olivia Owner"}, {kanal, who("editor"), "person", 1, 168 * time.Hour, "Elena Editor"}, {board, owner, "person", 1, 166 * time.Hour, "Olivia Owner"},
		{kanal, who("editor"), "plan", 0, 26 * time.Hour, "Accepted by itself"}, {board, owner, "plan", 0, 5 * time.Hour, ""}, {seedsRoute, owner, "plan", 0, 2 * time.Hour, ""},
	} {
		if err := walk(w.r, w.uid, w.cause, w.old, w.age, w.accept); err != nil {
			return err
		}
	}
	for _, p := range []struct {
		r            Row
		every, clock string
		trust        int
	}{{seedsRoute, "week", "06:00", -1}, {kanal, "weekday", "05:30", 40}, {board, "day", "07:15", -1}} {
		if _, err := a.DB.Run("UPDATE routes SET every=?, clock=?, day=1, next_at=?, trust=? WHERE id=?", p.every, p.clock, following(p.every, p.clock, 1, "UTC", now), p.trust, p.r.I("id")); err != nil {
			return err
		}
	}
	key := platform.Token(20)
	if _, err := a.DB.Run("UPDATE routes SET out_hash=?, out_start=? WHERE id=?", platform.Hash(key), key[:6], kanal.I("id")); err != nil {
		return err
	}
	if _, err := a.DB.Insert("blueprints", Row{"workspace_id": ws, "user_id": owner, "name": "Shop with article pages", "about": "Works for shops that show cards with a price and a page for each article.", "spec": bare(shop).text(), "created_at": ago(150 * time.Hour)}); err != nil {
		return err
	}
	if _, err := a.DB.Run("UPDATE notifications SET created_at=? WHERE title LIKE '%Harbour%'", ago(5*time.Hour)); err != nil {
		return err
	}
	if _, err := a.DB.Run("DELETE FROM hosts"); err != nil {
		return err
	}
	_, err = a.DB.Insert("posts", Row{"slug": "an-empty-table-is-not-a-result", "title": "An empty table is not a result", "summary": "What Wayleave does when a page changes under its rules.", "body": "Websites change. A class gets a new name, a price moves into another box, and a rule that worked for months finds nothing.\n\nMany collectors then write an empty table. Nobody notices until somebody asks why there were no prices in May.\n\nWayleave remembers how full each column was when you drew the route. When a rule that used to find something finds nothing in a whole run, the run says so, the earlier table keeps counting, and you get one message.\n\nThe repair starts on the page as the run met it. You point at one value again. The other columns stay as they are.", "created_at": ago(96 * time.Hour), "published": 1})
	return err
}
