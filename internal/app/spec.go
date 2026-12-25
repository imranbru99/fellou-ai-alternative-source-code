package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/page"
	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/platform"
)

const (
	maxCols  = 30
	maxPages = 200
	maxRows  = 5000
)

// Spec is a route: where it starts, how it walks and what it takes along.
type Spec struct {
	Start   []string `json:"start"`
	Entries string   `json:"entries,omitempty"` // rule for one entry of a list, empty for a page that is one entry
	Next    string   `json:"next,omitempty"`    // rule for the link to the next page
	Pages   int      `json:"pages,omitempty"`   // list pages for each start address
	Follow  string   `json:"follow,omitempty"`  // rule for the link to the page of an entry
	Cols    []Col    `json:"cols"`
	Filter  []Cond   `json:"filter,omitempty"`
	Stop    *Cond    `json:"stop,omitempty"`
	Join    *Join    `json:"join,omitempty"`
	Max     int      `json:"max,omitempty"`      // entries in one run
	Key     string   `json:"key,omitempty"`      // the column that tells entries apart
	EmptyOK bool     `json:"empty_ok,omitempty"` // a list without entries is normal
	LastID  int      `json:"last_id,omitempty"`
}

// Col is one column of the table.
type Col struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	From     string `json:"from"` // entry, page or inner
	Rule     string `json:"rule"` // empty for the entry itself
	Take     string `json:"take"` // text, link or image
	Kind     string `json:"kind"` // text, number or date
	After    string `json:"after,omitempty"`
	Before   string `json:"before,omitempty"`
	Format   string `json:"format,omitempty"`   // how numbers are written
	Order    string `json:"order,omitempty"`    // how dates are written
	Personal string `json:"personal,omitempty"` // why it looks like data about a person
	Seen     int    `json:"seen"`               // share of entries that had a value when it was drawn, in percent
}

// Cond is a condition on a column.
type Cond struct {
	Col string `json:"col"`
	Op  string `json:"op"`
	Val string `json:"val,omitempty"`
}

// Join looks up values in a list of the workspace.
type Join struct {
	List int64    `json:"list"`
	Col  string   `json:"col"`  // column of the table
	With string   `json:"with"` // column of the list
	Mode string   `json:"mode"` // add, only or without
	Add  []string `json:"add,omitempty"`
}

// Cell is one value with its evidence.
type Cell struct {
	V   string `json:"v"`             // the value that counts
	Raw string `json:"r,omitempty"`   // what the page said, if it is different
	At  string `json:"a,omitempty"`   // the place on the page
	N   int    `json:"n,omitempty"`   // number of the element
	P   int64  `json:"p,omitempty"`   // the visited page
	Ask string `json:"ask,omitempty"` // why a person should look at it
}

var ops = []string{"is", "is not", "contains", "lacks", "above", "below", "empty", "filled"}

func parseSpec(s string) Spec {
	var sp Spec
	_ = json.Unmarshal([]byte(s), &sp)
	return sp
}

func (sp Spec) text() string { b, _ := json.Marshal(sp); return string(b) }

func (sp Spec) col(id string) *Col {
	for i := range sp.Cols {
		if sp.Cols[i].ID == id {
			return &sp.Cols[i]
		}
	}
	return nil
}

func (sp Spec) has(from string) bool {
	return slices.ContainsFunc(sp.Cols, func(c Col) bool { return c.From == from })
}

func (sp Spec) personal() []Col {
	out := []Col{}
	for _, c := range sp.Cols {
		if c.Personal != "" {
			out = append(out, c)
		}
	}
	return out
}

// check makes sure that a route can run. It is applied to everything that comes from outside.
func (sp *Spec) check() error {
	for _, r := range []struct{ what, rule string }{{"entries", sp.Entries}, {"next page", sp.Next}, {"entry page", sp.Follow}} {
		if r.rule != "" {
			if _, err := page.ParseRule(r.rule); err != nil {
				return fail("The rule for the %s cannot be used: %s.", r.what, err)
			}
		}
	}
	if len(sp.Start) == 0 || len(sp.Start) > 20 {
		return fail("A route needs between 1 and 20 start addresses.")
	}
	if len(sp.Cols) > maxCols {
		return fail("A route can have up to %d columns.", maxCols)
	}
	if sp.Entries == "" {
		sp.Next, sp.Follow = "", ""
	}
	sp.Pages, sp.Max = min(max(sp.Pages, 1), maxPages), min(max(sp.Max, 1), maxRows)
	ids := map[string]bool{}
	for i := range sp.Cols {
		c := &sp.Cols[i]
		if c.ID == "" || ids[c.ID] || len(c.ID) > 8 {
			return fail("A column has no proper number.")
		}
		ids[c.ID] = true
		if c.Name = strings.TrimSpace(platform.Trunc(60, c.Name)); c.Name == "" {
			return fail("Give the column a name.")
		}
		if c.Rule != "" || c.From != "entry" {
			if _, err := page.ParseRule(c.Rule); err != nil {
				return fail("The rule for “%s” cannot be used: %s.", c.Name, err)
			}
		}
		if !slices.Contains([]string{"entry", "page", "inner"}, c.From) || !slices.Contains([]string{"text", "link", "image"}, c.Take) || !slices.Contains([]string{"text", "number", "date"}, c.Kind) || !slices.Contains([]string{"", "auto", "comma", "point"}, c.Format) || !slices.Contains([]string{"", "dmy", "mdy"}, c.Order) {
			return fail("The column “%s” has an unknown setting.", c.Name)
		}
		if c.Take != "text" {
			c.Kind = "text"
		}
		c.After, c.Before = platform.Trunc(100, c.After), platform.Trunc(100, c.Before)
		for _, o := range sp.Cols[:i] {
			if page.Fold(o.Name) == page.Fold(c.Name) {
				return fail("There is already a column with the name “%s”.", c.Name)
			}
		}
	}
	conds := slices.Clone(sp.Filter)
	if sp.Stop != nil {
		conds = append(conds, *sp.Stop)
	}
	if len(sp.Filter) > 10 {
		return fail("A route can have up to 10 conditions.")
	}
	for _, c := range conds {
		co := sp.col(c.Col)
		if co == nil || !slices.Contains(ops, c.Op) {
			return fail("A condition uses a column that does not exist.")
		}
		if c.Val == "" && c.Op != "empty" && c.Op != "filled" {
			return fail("The condition for “%s” needs a value.", co.Name)
		}
		if (c.Op == "above" || c.Op == "below") && co.Kind == "number" {
			if _, _, ok := page.Number(c.Val, page.Point, ""); !ok {
				return fail("The condition for “%s” needs a number.", co.Name)
			}
		}
	}
	if sp.Key != "" && sp.col(sp.Key) == nil {
		sp.Key = ""
	}
	if sp.Join != nil && sp.col(sp.Join.Col) == nil {
		return fail("The own list is joined with a column that does not exist.")
	}
	return nil
}

// convert reads one element for a column.
func (c Col) convert(d *page.Doc, n *html.Node) Cell {
	kind := c.Take
	if c.Take == "text" && c.Kind == "date" {
		kind = "date"
	}
	cell := Cell{N: d.Number(n), At: d.Place(n)}
	raw := d.Take(n, kind)
	if raw == "" {
		return Cell{}
	}
	cell.Raw = page.Trim(raw, 2000)
	v := cell.Raw
	if c.Take == "text" {
		v = page.Tidy(raw, c.After, c.Before)
	}
	switch c.Kind {
	case "number":
		num, sure, ok := page.Number(v, c.Format, d.Lang)
		switch {
		case !ok && v != "":
			cell.Ask = "no number in this text"
		case ok && !sure:
			cell.Ask = "can be read in two ways"
		}
		v = num
	case "date":
		day, sure, ok := page.Date(v, c.Order, d.Lang)
		if !ok && c.Take == "text" { // the machine-readable date was not usable, so read the visible text
			day, sure, ok = page.Date(page.Tidy(page.Text(n), c.After, c.Before), c.Order, d.Lang)
		}
		switch {
		case !ok && v != "":
			cell.Ask = "no full date in this text"
		case ok && !sure:
			cell.Ask = "day and month can be mixed up"
		}
		v = day
	}
	if cell.V = page.Trim(v, 2000); cell.V == cell.Raw {
		cell.Raw = ""
	}
	return cell
}

func rule(s string) *page.Rule {
	if s == "" {
		return nil
	}
	r, err := page.ParseRule(s)
	if err != nil {
		return nil
	}
	return r
}

func (c Col) read(d *page.Doc, r *page.Rule, scope *html.Node) Cell {
	n := scope
	if r != nil {
		m := d.Find(r, scope, 1)
		if len(m) == 0 {
			return Cell{}
		}
		n = m[0]
	}
	if n == nil {
		return Cell{}
	}
	return c.convert(d, n)
}

// entry is one entry of a list page.
type entry struct {
	cells map[string]Cell
	link  string
	near  string
}

// listed is what a list page holds.
type listed struct {
	entries []entry
	blank   int // blocks that match the rule but hold none of the values
	next    string
}

func (sp Spec) readList(d *page.Doc) listed {
	var out listed
	scopes := []*html.Node{nil}
	if sp.Entries != "" {
		scopes = d.Find(rule(sp.Entries), nil, maxRows)
	}
	rules, wide := map[string]*page.Rule{}, map[string]Cell{}
	for _, c := range sp.Cols {
		rules[c.ID] = rule(c.Rule)
		if c.From == "page" {
			wide[c.ID] = c.read(d, rules[c.ID], nil)
		}
	}
	follow := rule(sp.Follow)
	for _, sc := range scopes {
		e, any := entry{cells: map[string]Cell{}}, false
		for _, c := range sp.Cols {
			switch c.From {
			case "entry":
				e.cells[c.ID] = c.read(d, rules[c.ID], sc)
				any = any || e.cells[c.ID] != Cell{}
			case "page":
				e.cells[c.ID] = wide[c.ID]
				any = any || sp.Entries == "" && wide[c.ID] != Cell{}
			}
		}
		if follow != nil && sc != nil {
			if m := d.Find(follow, sc, 1); len(m) > 0 {
				e.link = d.Take(m[0], "link")
			}
			any = any || e.link != ""
		}
		if !any {
			out.blank++
			continue
		}
		if sc != nil {
			e.near = platform.Trunc(400, page.Text(sc))
		}
		out.entries = append(out.entries, e)
	}
	if sp.Next != "" {
		if m := d.Find(rule(sp.Next), nil, 1); len(m) > 0 {
			out.next = d.Take(m[0], "link")
		}
	}
	return out
}

func (sp Spec) readInner(d *page.Doc) map[string]Cell {
	out := map[string]Cell{}
	for _, c := range sp.Cols {
		if c.From == "inner" {
			out[c.ID] = c.read(d, rule(c.Rule), nil)
		}
	}
	return out
}

// holds tests a condition. An unreadable value fails every comparison with a number or a date.
func (c Cond) holds(co *Col, cell Cell) bool {
	v, w := page.Fold(cell.V), page.Fold(c.Val)
	switch c.Op {
	case "empty":
		return cell.V == ""
	case "filled":
		return cell.V != ""
	case "contains":
		return strings.Contains(v, w)
	case "lacks":
		return !strings.Contains(v, w)
	case "above", "below":
		if cell.V == "" {
			return false
		}
		if co.Kind == "number" {
			want, _, ok := page.Number(c.Val, page.Point, "")
			if !ok {
				return false
			}
			less, ok := page.Less(cell.V, want)
			more, _ := page.Less(want, cell.V)
			return ok && (c.Op == "below" && less || c.Op == "above" && more)
		}
		return c.Op == "below" && v < w || c.Op == "above" && v > w
	}
	same := v == w
	if co.Kind == "number" {
		if want, _, ok := page.Number(c.Val, page.Point, ""); ok {
			same = cell.V == want
		}
	}
	return same == (c.Op == "is")
}

func (c Cond) words(sp Spec) string {
	name := "?"
	if co := sp.col(c.Col); co != nil {
		name = co.Name
	}
	if c.Op == "empty" || c.Op == "filled" {
		return fmt.Sprintf("%s is %s", name, c.Op)
	}
	if c.Op == "above" || c.Op == "below" {
		return fmt.Sprintf("%s is %s %s", name, c.Op, c.Val)
	}
	return fmt.Sprintf("%s %s “%s”", name, c.Op, c.Val)
}
