package page

import (
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// Guess is one way to read the examples of a person.
type Guess struct {
	Rule  *Rule
	Nodes []*html.Node
}

var (
	stateClass = regexp.MustCompile(`(?i)^(odd|even|first|last|active|current|selected|hover|focus|open|opened|closed|new|sale|sold|soldout|hidden|visible|is-.*|has-.*|js-.*|ng-.*|lazy.*|loaded|post-\d+|item-\d+|id-?\d+)$`)
	madeClass  = regexp.MustCompile(`\d{3,}|^(css|sc|jsx|jss|emotion|styled)-|__[A-Za-z0-9]*\d[A-Za-z0-9]*$|^[a-z]{1,3}[A-Z0-9][A-Za-z0-9]{3,}$`)
	plainName  = regexp.MustCompile(`^[\p{L}_-][\p{L}\p{N}_-]*$`)
)

// steady keeps the classes that probably stay the same: no states and no names made by a build tool.
func steady(n *html.Node) []string {
	out := []string{}
	for _, c := range classes(n) {
		if len(out) < 4 && len(c) < 60 && plainName.MatchString(c) && !stateClass.MatchString(c) && !madeClass.MatchString(c) && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func steadyID(n *html.Node) string {
	id := attr(n, "id")
	digits := 0
	for _, r := range id {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	if id == "" || len(id) > 50 || digits > 1 || !plainName.MatchString(id) {
		return ""
	}
	return id
}

// chain lists the elements from below top down to n.
func chain(n, top *html.Node) []*html.Node {
	out := []*html.Node{}
	for ; n != nil && n != top && n.Type == html.ElementNode && n.Data != "html" && n.Data != "body"; n = n.Parent {
		out = append(out, n)
	}
	slices.Reverse(out)
	return out
}

func (d *Doc) twins(n *html.Node, p part) int {
	c := 0
	p.nth = 0
	for s := n.Parent.FirstChild; s != nil; s = s.NextSibling {
		if s.Type == html.ElementNode && d.fits(p, s) {
			c++
		}
	}
	return c
}

// describe writes the way to the examples. All chains have the same length.
func (d *Doc) describe(chains [][]*html.Node, repeat int) []part {
	parts := []part{}
	split := false // below the first difference, the examples stand in different entries
	for i := range chains[0] {
		first := chains[0][i]
		p := part{comb: '>', tag: first.Data, classes: steady(first)}
		same, at := true, 0
		for k, c := range chains {
			if c[i] != first {
				same = false
			}
			if c[i].Data != p.tag {
				p.tag = ""
			}
			p.classes = slices.DeleteFunc(p.classes, func(x string) bool { return !slices.Contains(classes(c[i]), x) })
			a, _ := d.among(c[i])
			if k == 0 {
				at = a
			} else if a != at {
				at = 0
			}
		}
		if i == 0 {
			p.comb = ' '
		}
		differs := !same && !split || len(chains) == 1 && i == repeat
		if differs {
			split = true
		}
		if same && len(chains[0]) > 0 && !split {
			p.id = steadyID(first)
		}
		if !differs && at > 0 && p.id == "" && p.tag != "" && d.twins(first, p) > 1 {
			p.nth = at
		}
		parts = append(parts, p)
	}
	return parts
}

func equal(a, b []*html.Node) bool { return slices.Equal(a, b) }

func anchored(ps []part) bool {
	for _, p := range ps {
		if p.id != "" || len(p.classes) > 0 || p.text != "" || p.label != "" || len(p.attrs) > 0 {
			return true
		}
	}
	return false
}

// shorten finds the shortest ending of a rule that still finds exactly the same places.
// Less of the page in the rule means that fewer changes of the layout can break it.
func shorten(ps []part, same func(*Rule) bool) *Rule {
	try := func(ps []part) *Rule {
		c := slices.Clone(ps)
		if len(c) > 0 && c[0].comb != '+' {
			c[0].comb = ' '
		}
		if r := newRule(c); same(r) {
			return r
		}
		return nil
	}
	best := newRule(ps)
	for i := len(ps) - 1; i >= 0; i-- {
		if ps[i].comb == '+' || !anchored(ps[i:]) && i > 0 && len(ps)-i < 3 {
			continue
		}
		if r := try(ps[i:]); r != nil {
			best = r
			break
		}
	}
	// positions that are not needed are the first thing that a new layout breaks
	for i := range best.parts {
		if best.parts[i].nth > 0 {
			c := slices.Clone(best.parts)
			c[i].nth = 0
			if r := newRule(c); same(r) {
				best = r
			}
		}
	}
	return best
}

func subset(small, big []*html.Node) bool {
	for _, n := range small {
		if !slices.Contains(big, n) {
			return false
		}
	}
	return true
}

func (d *Doc) wide(r *Rule, top *html.Node) []*html.Node { return d.Find(r, top, 5000) }

// loosen removes classes when that finds the value in more entries, but never twice in one entry.
func (d *Doc) loosen(ps []part, repeat int, top *html.Node) []part {
	entry := func(n *html.Node) *html.Node {
		for i := len(ps) - 1; i > repeat; i-- {
			n = n.Parent
		}
		return n
	}
	count := func(ps []part) (rows int, once bool) {
		seen := map[*html.Node]bool{}
		once = true
		for _, n := range d.wide(newRule(ps), top) {
			e := entry(n)
			if seen[e] {
				once = false
			}
			seen[e] = true
		}
		return len(seen), once
	}
	have, _ := count(ps)
	for i := range ps {
		for _, c := range slices.Clone(ps[i].classes) {
			t := slices.Clone(ps)
			t[i].classes = slices.DeleteFunc(slices.Clone(t[i].classes), func(x string) bool { return x == c })
			if i == repeat && len(t[i].classes) == 0 {
				continue // without any name, the entry could be everything
			}
			if n, once := count(t); once && n > have {
				ps, have = t, n
			}
		}
	}
	return ps
}

// Similar finds everything that is like the examples. The first guess is the best one.
func (d *Doc) Similar(examples []*html.Node) []Guess {
	if len(examples) == 0 {
		return nil
	}
	out := []Guess{}
	add := func(ps []part, need int) {
		if len(ps) == 0 {
			return
		}
		all := d.wide(newRule(ps), nil)
		if len(all) < need || !subset(examples, all) {
			return
		}
		for _, g := range out {
			if equal(g.Nodes, all) {
				return
			}
		}
		out = append(out, Guess{shorten(ps, func(r *Rule) bool { return equal(d.wide(r, nil), all) }), all})
	}
	chains := [][]*html.Node{}
	for _, e := range examples {
		chains = append(chains, chain(e, nil))
	}
	if len(examples) == 1 {
		c := chains[0]
		type way struct {
			ps    []part
			score float64
		}
		ways := []way{}
		for i := range c {
			if _, of := d.among(c[i]); of < 2 {
				continue
			}
			ps := d.loosen(d.describe(chains, i), i, nil)
			n := float64(len(d.wide(newRule(ps), nil)))
			if n < 2 {
				continue
			}
			switch c[i].Data {
			case "td", "th", "dd", "dt":
				n *= .05 // cells of one entry are different things
			}
			ways = append(ways, way{ps, n})
		}
		slices.SortStableFunc(ways, func(a, b way) int {
			switch {
			case a.score > b.score:
				return -1
			case a.score < b.score:
				return 1
			}
			return 0
		})
		for _, w := range ways {
			add(w.ps, 2)
		}
		add(d.describe(chains, -1), 1)
		return out[:min(len(out), 5)]
	}
	even := true
	for _, c := range chains {
		even = even && len(c) == len(chains[0])
	}
	if !even { // compare from the examples upwards, as far as the tags agree
		short := len(chains[0])
		for _, c := range chains {
			short = min(short, len(c))
		}
		k := 0
		for k < short {
			t := chains[0][len(chains[0])-1-k].Data
			if slices.ContainsFunc(chains, func(c []*html.Node) bool { return c[len(c)-1-k].Data != t }) {
				break
			}
			k++
		}
		if k == 0 {
			return nil
		}
		for i := range chains {
			chains[i] = chains[i][len(chains[i])-k:]
		}
	}
	ps := d.describe(chains, -1)
	if ps[len(ps)-1].tag == "" && len(ps[len(ps)-1].classes) == 0 {
		return nil
	}
	add(ps, len(examples))
	loose := slices.Clone(ps)
	for i := range loose {
		loose[i].nth = 0
	}
	add(loose, len(examples))
	return out
}

// Entries finds the blocks that hold one value each, and a rule for them.
func (d *Doc) Entries(values []*html.Node) *Guess {
	if len(values) < 2 {
		return nil
	}
	holds := map[*html.Node]int{}
	for _, v := range values {
		for p := v; p != nil; p = p.Parent {
			holds[p]++
		}
	}
	rows := []*html.Node{}
	for _, v := range values {
		r := v
		for r.Parent != nil && holds[r.Parent] == 1 && r.Parent.Type == html.ElementNode {
			r = r.Parent
		}
		rows = append(rows, r)
	}
	step := max(1, len(rows)/40)
	some := []*html.Node{}
	for i := 0; i < len(rows); i += step {
		some = append(some, rows[i])
	}
	if some[len(some)-1] != rows[len(rows)-1] {
		some = append(some, rows[len(rows)-1])
	}
	for _, g := range d.Similar(some) {
		if len(g.Nodes) <= len(rows)*3/2+2 && subset(rows, g.Nodes) {
			return &g
		}
	}
	return nil
}

// Row returns the entry that holds n.
func Row(rows []*html.Node, n *html.Node) *html.Node {
	for p := n; p != nil; p = p.Parent {
		if slices.Contains(rows, p) {
			return p
		}
	}
	return nil
}

// Part is a value inside an entry, or on a page of its own.
type Part struct {
	Rule  *Rule  // nil means the entry itself
	After string // text to leave out in front of the value
	Found int    // entries that have it
}

// Inside describes where n stands in its entry, so that the same place is found in all entries.
// For a page of its own, scopes holds one nil for the whole page.
func (d *Doc) Inside(scopes []*html.Node, scope, n *html.Node) []Part {
	if n == scope {
		return []Part{{Found: len(scopes)}}
	}
	if len(scopes) > 200 {
		scopes = scopes[:200]
	}
	first := func(r *Rule) ([]*html.Node, int) {
		out, found := []*html.Node{}, 0
		for _, s := range scopes {
			m := d.Find(r, s, 1)
			if len(m) == 0 {
				out = append(out, nil)
				continue
			}
			out = append(out, m[0])
			found++
		}
		return out, found
	}
	hits := func(r *Rule) bool { m := d.Find(r, scope, 1); return len(m) == 1 && m[0] == n }
	out := []Part{}
	add := func(ps []part, after string) {
		full := newRule(ps)
		if !hits(full) {
			return
		}
		want, found := first(full)
		r := shorten(ps, func(r *Rule) bool { got, _ := first(r); return equal(got, want) })
		for _, o := range out {
			if o.Rule.String() == r.String() {
				return
			}
		}
		out = append(out, Part{r, after, found})
	}
	for _, l := range d.named(n) {
		if hits(newRule(l.ps)) {
			add(l.ps, l.after)
		}
	}
	c := chain(n, scope)
	if len(c) == 0 {
		return out
	}
	ps := d.describe([][]*html.Node{c}, -1)
	if scope != nil {
		ps[0].comb = '>'
		for i := range ps {
			ps[i].id = ""
			if a, _ := d.among(c[i]); ps[i].nth == 0 && d.twins(c[i], ps[i]) > 1 {
				ps[i].nth = a
			}
		}
	}
	if len(scopes) > 1 { // a class that only some entries have is not a good description
		_, have := first(newRule(ps))
		for i := range ps {
			for _, x := range slices.Clone(ps[i].classes) {
				t := slices.Clone(ps)
				t[i].classes = slices.DeleteFunc(slices.Clone(t[i].classes), func(y string) bool { return y == x })
				if r := newRule(t); hits(r) {
					if _, f := first(r); f > have {
						ps, have = t, f
					}
				}
			}
		}
	}
	add(ps, "")
	slices.SortStableFunc(out, func(a, b Part) int { return b.Found - a.Found })
	return out
}

type namedWay struct {
	ps    []part
	after string
}

func label(s string) bool {
	n := len([]rune(s))
	return n > 1 && n <= 40 && strings.ContainsFunc(s, func(r rune) bool { return r > 64 })
}

// named describes a value by the word in front of it: a table head, a term or “Weight: 5 g”.
func (d *Doc) named(n *html.Node) []namedWay {
	out := []namedWay{}
	for x, below := n, []part(nil); x != nil && len(below) < 3; x = x.Parent {
		if x.Data == "td" || x.Data == "dd" {
			for s := x.PrevSibling; s != nil; s = s.PrevSibling {
				if s.Type != html.ElementNode {
					continue
				}
				if t := Text(s); (s.Data == "th" || s.Data == "dt" || s.Data == "td") && label(t) && (s.Data != "td" || strings.HasSuffix(t, ":") || d.pairs(x.Parent)) {
					out = append(out, namedWay{append([]part{{comb: ' ', tag: s.Data, text: t}, {comb: '+', tag: x.Data}}, below...), ""})
				}
				break
			}
			break
		}
		if x.Type != html.ElementNode {
			break
		}
		p := part{comb: '>', tag: x.Data, classes: steady(x)}
		if a, of := d.among(x); of > 1 {
			p.nth = a
		}
		below = append([]part{p}, below...)
	}
	switch n.Data {
	case "li", "p", "div", "span":
		t := Text(n)
		if i := strings.Index(t, ":"); i > 0 && i < len(t)-1 && label(t[:i]) && !strings.Contains(t[:i], "http") {
			out = append(out, namedWay{[]part{{comb: ' ', tag: n.Data, label: t[:i+1]}}, t[:i+1]})
		}
	}
	return out
}

// pairs reports whether a table is made of rows with a name and a value.
func (d *Doc) pairs(tr *html.Node) bool {
	if tr == nil || tr.Parent == nil || tr.Data != "tr" {
		return false
	}
	rows := 0
	for r := tr.Parent.FirstChild; r != nil; r = r.NextSibling {
		if r.Type != html.ElementNode {
			continue
		}
		cells := 0
		for c := r.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				cells++
			}
		}
		if cells != 2 {
			return false
		}
		rows++
	}
	return rows > 1
}

var nextWords = []string{"next", "next page", "older posts", "older", "weiter", "nächste", "nächste seite", "suivant", "page suivante", "siguiente", "página siguiente", "próxima", "próximo", "seguinte", "successivo", "successiva", "avanti", "volgende", "następna", "nästa", "næste", "sonraki", "следующая", "вперед", "далее", "পরবর্তী", "التالي", "次へ", "次のページ", "下一页", "下一頁", "다음"}

func bare(s string) string {
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "›»→>≫❯"))
}

// NextLink describes a link to the following page. With n it is the link that a person clicked, otherwise it is looked for.
func (d *Doc) NextLink(n *html.Node) *Guess {
	ways := func(a *html.Node) *Guess {
		cand := []*Rule{}
		if slices.Contains(strings.Fields(strings.ToLower(attr(a, "rel"))), "next") {
			cand = append(cand, newRule([]part{{comb: ' ', tag: a.Data, attrs: [][2]string{{"rel", attr(a, "rel")}}}}))
		}
		if t := text(a, 60); t != "" && len([]rune(t)) < 40 && !strings.ContainsAny(t, "0123456789") {
			cand = append(cand, newRule([]part{{comb: ' ', tag: a.Data, text: t}}))
		}
		if l := attr(a, "aria-label"); l != "" && !strings.ContainsAny(l, "0123456789") {
			cand = append(cand, newRule([]part{{comb: ' ', tag: a.Data, attrs: [][2]string{{"aria-label", l}}}}))
		}
		for _, r := range cand {
			if m := d.Find(r, nil, 1); len(m) == 1 && (m[0] == a || d.Take(m[0], "link") == d.Take(a, "link")) {
				return &Guess{r, []*html.Node{a}}
			}
		}
		for _, g := range d.Inside([]*html.Node{nil}, nil, a) {
			return &Guess{g.Rule, []*html.Node{a}}
		}
		return nil
	}
	if n != nil {
		a := anchor(n)
		if a == nil {
			return nil
		}
		return ways(a)
	}
	var word *html.Node
	for _, x := range d.Nodes {
		if (x.Data == "a" || x.Data == "link") && has(x, "href") && d.Take(x, "link") != "" {
			if slices.Contains(strings.Fields(strings.ToLower(attr(x, "rel"))), "next") {
				return ways(x)
			}
			if word == nil && x.Data == "a" {
				t := strings.ToLower(bare(text(x, 60)))
				if slices.Contains(nextWords, t) || slices.Contains(nextWords, strings.ToLower(attr(x, "aria-label"))) {
					word = x
				}
			}
		}
	}
	if word == nil {
		return nil
	}
	return ways(word)
}

// Holding finds the smallest elements whose whole text is s.
func (d *Doc) Holding(s string) []*html.Node {
	s = squeeze(s, 300)
	out := []*html.Node{}
	if s == "" {
		return out
	}
	for i := len(d.Nodes) - 1; i >= 0 && len(out) < 50; i-- {
		n := d.Nodes[i]
		if silent(n) || hiddenIn(n) || !strings.EqualFold(text(n, len(s)+20), s) {
			continue
		}
		if slices.ContainsFunc(out, func(o *html.Node) bool {
			for p := o.Parent; p != nil; p = p.Parent {
				if p == n {
					return true
				}
			}
			return false
		}) {
			continue
		}
		out = append(out, n)
	}
	slices.Reverse(out)
	return out
}

// Name suggests a name for a column.
func (d *Doc) Name(n *html.Node, r *Rule, after string) string {
	tidy := func(s string) string {
		s = strings.TrimSpace(strings.Trim(strings.NewReplacer("-", " ", "_", " ").Replace(s), ": "))
		if rs := []rune(s); len(rs) > 0 {
			s = strings.ToUpper(string(rs[:1])) + string(rs[1:])
		}
		return squeeze(s, 40)
	}
	if after != "" {
		return tidy(after)
	}
	if r != nil {
		for _, p := range r.parts {
			if p.text != "" {
				return tidy(p.text)
			}
		}
	}
	for x := n; x != nil; x = x.Parent { // the head of a table column
		if x.Data == "td" {
			col := 0
			for s := x.PrevSibling; s != nil; s = s.PrevSibling {
				if s.Type == html.ElementNode {
					col++
				}
			}
			for t := x.Parent; t != nil; t = t.Parent {
				if t.Data == "table" {
					for h := next(t, t); h != nil; h = next(h, t) {
						if h.Type == html.ElementNode && h.Data == "tr" {
							for c := h.FirstChild; c != nil; c = c.NextSibling {
								if c.Type == html.ElementNode {
									if col == 0 && c.Data == "th" {
										return tidy(Text(c))
									}
									col--
								}
							}
							break
						}
					}
					break
				}
			}
			break
		}
	}
	for x, i := n, 0; x != nil && i < 2; x, i = x.Parent, i+1 {
		if p := attr(x, "itemprop"); p != "" {
			return tidy(p)
		}
		if cs := steady(x); len(cs) > 0 && i == 0 {
			c := cs[len(cs)-1]
			if k := strings.LastIndex(c, "__"); k >= 0 {
				c = c[k+2:]
			}
			return tidy(c)
		}
	}
	switch {
	case strings.HasPrefix(n.Data, "h") && len(n.Data) == 2, n.Data == "a":
		return "Title"
	case n.Data == "img":
		return "Picture"
	case n.Data == "time":
		return "Date"
	}
	return ""
}
