package page

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// Rule finds elements. Its written form is a small part of CSS: tag, #id, .class, [name=value], the steps
// " ", ">" and "+", and three additions: :nth(2) counts neighbours with the same tag, :text("Price") needs
// exactly this text, :label("Price") needs a text that begins with it.
type Rule struct {
	parts []part
	src   string
}

type part struct {
	comb    byte // ' ', '>' or '+'
	tag, id string
	classes []string
	attrs   [][2]string
	nth     int
	text    string
	label   string
}

const maxParts = 14

func (p part) String() string {
	var b strings.Builder
	b.WriteString(p.tag)
	if p.id != "" {
		b.WriteString("#" + p.id)
	}
	for _, c := range p.classes {
		b.WriteString("." + c)
	}
	for _, a := range p.attrs {
		if a[1] == "" {
			b.WriteString("[" + a[0] + "]")
		} else {
			b.WriteString("[" + a[0] + "=" + strconv.Quote(a[1]) + "]")
		}
	}
	if p.nth > 0 {
		fmt.Fprintf(&b, ":nth(%d)", p.nth)
	}
	if p.text != "" {
		b.WriteString(":text(" + strconv.Quote(p.text) + ")")
	}
	if p.label != "" {
		b.WriteString(":label(" + strconv.Quote(p.label) + ")")
	}
	if b.Len() == 0 {
		return "*"
	}
	return b.String()
}

func newRule(parts []part) *Rule {
	var b strings.Builder
	for i, p := range parts {
		switch {
		case p.comb != ' ' && i == 0:
			b.WriteString(string(p.comb) + " ")
		case p.comb != ' ':
			b.WriteString(" " + string(p.comb) + " ")
		case i > 0:
			b.WriteByte(' ')
		}
		b.WriteString(p.String())
	}
	return &Rule{parts, b.String()}
}

func (r *Rule) String() string {
	if r == nil {
		return ""
	}
	return r.src
}

func ident(r rune) bool { return r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// ParseRule reads the written form.
func ParseRule(s string) (*Rule, error) {
	s = strings.TrimSpace(s)
	if len(s) > 600 {
		return nil, fmt.Errorf("the rule is longer than 600 letters")
	}
	rs, i, parts := []rune(s), 0, []part{}
	space := func() bool {
		st := i
		for i < len(rs) && unicode.IsSpace(rs[i]) {
			i++
		}
		return i > st
	}
	name := func() string {
		st := i
		for i < len(rs) && ident(rs[i]) {
			i++
		}
		return string(rs[st:i])
	}
	quoted := func(end rune) (string, error) {
		if i < len(rs) && rs[i] == '"' {
			st := i
			for i++; i < len(rs) && rs[i] != '"'; i++ {
				if rs[i] == '\\' {
					i++
				}
			}
			if i >= len(rs) {
				return "", fmt.Errorf("a quotation mark is missing")
			}
			i++
			v, err := strconv.Unquote(string(rs[st:i]))
			if err != nil {
				return "", fmt.Errorf("the text in quotation marks is not readable")
			}
			return v, nil
		}
		st := i
		for i < len(rs) && rs[i] != end {
			i++
		}
		return strings.TrimSpace(string(rs[st:i])), nil
	}
	if s == "" {
		return nil, fmt.Errorf("the rule is empty")
	}
	for i < len(rs) {
		p := part{comb: ' '}
		space()
		if i < len(rs) && (rs[i] == '>' || rs[i] == '+') {
			if rs[i] == '+' && len(parts) == 0 {
				return nil, fmt.Errorf("a rule cannot begin with +")
			}
			p.comb = byte(rs[i])
			i++
			space()
		}
		st := i
		if i < len(rs) && rs[i] == '*' {
			i++
		} else {
			p.tag = strings.ToLower(name())
		}
	inner:
		for i < len(rs) {
			switch rs[i] {
			case '#':
				i++
				if p.id = name(); p.id == "" {
					return nil, fmt.Errorf("a name is missing after #")
				}
			case '.':
				i++
				c := name()
				if c == "" {
					return nil, fmt.Errorf("a name is missing after the dot")
				}
				p.classes = append(p.classes, c)
			case '[':
				i++
				k := strings.ToLower(name())
				if k == "" {
					return nil, fmt.Errorf("a name is missing after [")
				}
				v := ""
				if i < len(rs) && rs[i] == '=' {
					i++
					var err error
					if v, err = quoted(']'); err != nil {
						return nil, err
					}
				}
				if i >= len(rs) || rs[i] != ']' {
					return nil, fmt.Errorf("a ] is missing")
				}
				i++
				p.attrs = append(p.attrs, [2]string{k, v})
			case ':':
				i++
				f := name()
				if i >= len(rs) || rs[i] != '(' {
					return nil, fmt.Errorf("after “:%s” a bracket is missing", f)
				}
				i++
				v, err := quoted(')')
				if err != nil {
					return nil, err
				}
				if i >= len(rs) || rs[i] != ')' {
					return nil, fmt.Errorf("a ) is missing")
				}
				i++
				switch f {
				case "nth":
					n, err := strconv.Atoi(v)
					if err != nil || n < 1 || n > 100000 {
						return nil, fmt.Errorf(":nth needs a number from 1")
					}
					p.nth = n
				case "text":
					p.text = squeeze(v, 200)
				case "label":
					p.label = squeeze(v, 200)
				default:
					return nil, fmt.Errorf("“:%s” is not known. Use :nth, :text or :label", f)
				}
				if v == "" {
					return nil, fmt.Errorf("the brackets after “:%s” are empty", f)
				}
			default:
				break inner
			}
		}
		if i == st {
			if i < len(rs) {
				return nil, fmt.Errorf("“%c” is not expected here", rs[i])
			}
			return nil, fmt.Errorf("the rule ends too early")
		}
		if parts = append(parts, p); len(parts) > maxParts {
			return nil, fmt.Errorf("the rule has more than %d steps", maxParts)
		}
		if space(); i < len(rs) && !ident(rs[i]) && !strings.ContainsRune(">+*.#[:", rs[i]) {
			return nil, fmt.Errorf("“%c” is not expected here", rs[i])
		}
	}
	return newRule(parts), nil
}

func classes(n *html.Node) []string { return strings.Fields(attr(n, "class")) }

func (d *Doc) fits(p part, n *html.Node) bool {
	if p.tag != "" && n.Data != p.tag || p.id != "" && attr(n, "id") != p.id {
		return false
	}
	if len(p.classes) > 0 {
		cs := classes(n)
		for _, c := range p.classes {
			if !slices.Contains(cs, c) {
				return false
			}
		}
	}
	for _, a := range p.attrs {
		if a[1] == "" && !has(n, a[0]) || a[1] != "" && attr(n, a[0]) != a[1] {
			return false
		}
	}
	if p.nth > 0 {
		if at, _ := d.among(n); at != p.nth {
			return false
		}
	}
	if p.text != "" && !strings.EqualFold(text(n, len(p.text)+40), p.text) {
		return false
	}
	return p.label == "" || startsFold(text(n, 300), p.label)
}

// startsFold compares letter by letter: a letter may change its length when its case changes.
func startsFold(s, want string) bool {
	_, ok := cutFold(s, want)
	return ok
}

func cutFold(s, want string) (rest string, ok bool) {
	a, b := []rune(s), []rune(want)
	if len(a) < len(b) || !strings.EqualFold(string(a[:len(b)]), want) {
		return s, false
	}
	return string(a[len(b):]), true
}

// Find lists the matches in the order of the page. With a scope only elements inside it count, and the
// first step of the rule must stand inside it as well. work limits the effort for one call.
func (d *Doc) Find(r *Rule, scope *html.Node, limit int) []*html.Node {
	if r == nil || len(r.parts) == 0 {
		return nil
	}
	top := scope
	if top == nil {
		top = d.Root
	}
	work, out := 4_000_000, []*html.Node{}
	last := r.parts[len(r.parts)-1]
	for n := next(top, top); n != nil; n = next(n, top) {
		if work--; work < 0 {
			break
		}
		if n.Type != html.ElementNode || !d.fits(last, n) {
			continue
		}
		if d.up(r, n, len(r.parts)-1, top, &work) {
			if out = append(out, n); limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out
}

func (d *Doc) up(r *Rule, n *html.Node, i int, top *html.Node, work *int) bool {
	if *work--; *work < 0 {
		return false
	}
	if i == 0 {
		return r.parts[0].comb != '>' || n.Parent == top
	}
	p := r.parts[i-1]
	switch r.parts[i].comb {
	case '>':
		return n.Parent != nil && n.Parent != top && n.Parent.Type == html.ElementNode && d.fits(p, n.Parent) && d.up(r, n.Parent, i-1, top, work)
	case '+':
		for s := n.PrevSibling; s != nil; s = s.PrevSibling {
			if s.Type == html.ElementNode {
				return d.fits(p, s) && d.up(r, s, i-1, top, work)
			}
		}
		return false
	}
	for a := n.Parent; a != nil && a != top; a = a.Parent {
		if *work--; *work < 0 {
			return false
		}
		if a.Type == html.ElementNode && d.fits(p, a) && d.up(r, a, i-1, top, work) {
			return true
		}
	}
	return false
}
