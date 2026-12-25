// Package page reads HTML that other people wrote: it decodes and parses it, finds places in it by rules,
// works out rules from examples that a person points at, and reads numbers and dates from text.
package page

import (
	"bytes"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
	"golang.org/x/text/encoding/charmap"
)

// MaxNodes is the number of elements that are read from one page.
const MaxNodes = 120000

// Doc is one parsed page. Its elements are numbered in the order of the source.
type Doc struct {
	Root    *html.Node
	Nodes   []*html.Node
	Base    *url.URL
	Lang    string
	Title   string
	Scripts int
	Letters int  // visible letters
	Cut     bool // the page has more elements than MaxNodes
	num     map[*html.Node]int
	at, of  []int32 // place among the neighbours with the same tag, and their number
}

// ErrUnreadable says that the parser gave up.
var ErrUnreadable = errors.New("the page is not readable HTML")

// Decode turns the bytes of a page into UTF-8. A wrong label is corrected when the bytes prove it wrong.
func Decode(body []byte, contentType string) string {
	if utf8.Valid(body) {
		many := bytes.ContainsFunc(body, func(r rune) bool { return r > 127 })
		if enc, name, sure := charset.DetermineEncoding(body, contentType); !many && sure && name != "utf-8" {
			if b, err := enc.NewDecoder().Bytes(body); err == nil { // for example ISO-2022-JP, which only uses ASCII bytes
				return clean(b)
			}
		}
		return clean(body)
	}
	enc, name, _ := charset.DetermineEncoding(body, contentType)
	if name == "utf-8" { // it says so, but it is not true
		good, bad := 0, 0
		for i := 0; i < len(body); {
			r, w := utf8.DecodeRune(body[i:])
			if r == utf8.RuneError && w == 1 {
				bad++
			} else if w > 1 {
				good++
			}
			i += w
		}
		if bad > good {
			enc = charmap.Windows1252
		}
	}
	b, err := enc.NewDecoder().Bytes(body)
	if err != nil {
		b = bytes.ToValidUTF8(body, []byte("\ufffd"))
	}
	return clean(b)
}

func clean(b []byte) string {
	return strings.ReplaceAll(strings.TrimPrefix(string(bytes.ToValidUTF8(b, []byte("\ufffd"))), "\ufeff"), "\x00", "")
}

// Parse reads decoded HTML that came from address.
func Parse(text, address string) (*Doc, error) {
	root, err := html.ParseWithOptions(strings.NewReader(text), html.ParseOptionEnableScripting(false))
	if err != nil || root == nil {
		return nil, ErrUnreadable
	}
	d := &Doc{Root: root, num: map[*html.Node]int{}}
	d.Base, _ = url.Parse(address)
	if d.Base == nil {
		d.Base = &url.URL{}
	}
	based := false
	for n := root; n != nil; n = next(n, root) {
		if n.Type != html.ElementNode {
			if n.Type == html.TextNode && !hiddenIn(n) {
				for _, r := range n.Data {
					if unicode.IsLetter(r) || unicode.IsDigit(r) {
						d.Letters++
					}
				}
			}
			continue
		}
		if len(d.Nodes) >= MaxNodes {
			d.Cut = true
			break
		}
		d.num[n] = len(d.Nodes)
		d.Nodes = append(d.Nodes, n)
		switch n.Data {
		case "html":
			d.Lang = strings.ToLower(strings.TrimSpace(attr(n, "lang")))
		case "base":
			if h := strings.TrimSpace(attr(n, "href")); h != "" && !based {
				if u, err := d.Base.Parse(h); err == nil && web(u) {
					d.Base, based = u, true
				}
			}
		case "script":
			if t := strings.ToLower(attr(n, "type")); t == "" || strings.Contains(t, "javascript") || t == "module" {
				d.Scripts++
			}
		case "title":
			if d.Title == "" && n.Namespace == "" {
				d.Title = squeeze(raw(n), 200)
			}
		}
	}
	d.at, d.of = make([]int32, len(d.Nodes)), make([]int32, len(d.Nodes))
	for _, p := range append([]*html.Node{root}, d.Nodes...) {
		seen := map[string]int32{}
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if i, ok := d.num[c]; ok {
				seen[c.Data]++
				d.at[i] = seen[c.Data]
			}
		}
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if i, ok := d.num[c]; ok {
				d.of[i] = seen[c.Data]
			}
		}
	}
	return d, nil
}

// next walks through the tree in the order of the source, without recursion.
func next(n, top *html.Node) *html.Node {
	if n.FirstChild != nil {
		return n.FirstChild
	}
	for n != nil && n != top {
		if n.NextSibling != nil {
			return n.NextSibling
		}
		n = n.Parent
	}
	return nil
}

func skip(n, top *html.Node) *html.Node {
	for n != nil && n != top {
		if n.NextSibling != nil {
			return n.NextSibling
		}
		n = n.Parent
	}
	return nil
}

func web(u *url.URL) bool {
	return u != nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k && a.Namespace == "" {
			return a.Val
		}
	}
	return ""
}

func has(n *html.Node, k string) bool {
	for _, a := range n.Attr {
		if a.Key == k {
			return true
		}
	}
	return false
}

func silent(n *html.Node) bool {
	switch n.Data {
	case "script", "style", "template", "head", "iframe", "object", "noembed", "noframes", "svg", "math", "canvas", "audio", "video":
		return true
	}
	return false
}

func hiddenIn(n *html.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == html.ElementNode && silent(p) {
			return true
		}
	}
	return false
}

func block(n *html.Node) bool {
	switch n.Data {
	case "a", "abbr", "b", "bdi", "bdo", "cite", "code", "data", "em", "font", "i", "kbd", "mark", "q", "s", "samp", "small", "span", "strong", "sub", "sup", "time", "u", "var", "wbr", "ins", "del", "label", "picture", "img":
		return false
	}
	return true
}

func raw(n *html.Node) string {
	var b strings.Builder
	for x := n; x != nil; x = next(x, n) {
		if x.Type == html.TextNode {
			b.WriteString(x.Data)
		}
	}
	return b.String()
}

// Text is the visible text of an element with single spaces.
func Text(n *html.Node) string { return text(n, 4000) }

func text(n *html.Node, limit int) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	for x := n; x != nil; {
		if x.Type == html.TextNode {
			b.WriteString(x.Data)
			if b.Len() > limit*8 {
				break
			}
		} else if x.Type == html.ElementNode {
			if silent(x) {
				x = skip(x, n)
				b.WriteByte(' ')
				continue
			}
			if block(x) {
				b.WriteByte(' ')
			}
		}
		// a block also ends with a space
		if x.FirstChild == nil {
			for y := x; y != nil && y != n && y.NextSibling == nil; y = y.Parent {
				if y.Parent != nil && y.Parent.Type == html.ElementNode && block(y.Parent) {
					b.WriteByte(' ')
					break
				}
			}
		}
		x = next(x, n)
	}
	return squeeze(b.String(), limit)
}

func squeeze(s string, limit int) string {
	var b strings.Builder
	gap, n := false, 0
	for _, r := range s {
		if unicode.IsSpace(r) || r == '\u200b' || r == '\ufeff' || r == '\u00ad' {
			gap = gap || r != '\u00ad' && r != '\u200b' && r != '\ufeff'
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		if gap && b.Len() > 0 {
			b.WriteByte(' ')
			n++
		}
		gap = false
		b.WriteRune(r)
		if n++; n >= limit {
			b.WriteString("…")
			break
		}
	}
	return b.String()
}

// Number returns the position of an element, or -1.
func (d *Doc) Number(n *html.Node) int {
	if i, ok := d.num[n]; ok {
		return i
	}
	return -1
}

// Link resolves an address of the page. Anything that is not a web address gives an empty text.
func (d *Doc) Link(ref string) string {
	ref = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r == '\r' {
			return -1
		}
		return r
	}, strings.TrimSpace(ref))
	if ref == "" || len(ref) > 2000 {
		return ""
	}
	u, err := d.Base.Parse(ref)
	if err != nil || !web(u) || u.User != nil {
		return ""
	}
	u.Fragment = ""
	u.RawFragment = ""
	return u.String()
}

// Take reads one element as text, link, picture or date text.
func (d *Doc) Take(n *html.Node, kind string) string {
	if n == nil {
		return ""
	}
	switch kind {
	case "link":
		if a := anchor(n); a != nil {
			return d.Link(attr(a, "href"))
		}
		return ""
	case "image":
		for x := n; x != nil; x = next(x, n) {
			if x.Type != html.ElementNode {
				continue
			}
			if x.Data == "img" || x.Data == "source" {
				for _, k := range []string{"src", "data-src", "data-lazy-src", "srcset", "data-srcset"} {
					v := strings.TrimSpace(attr(x, k))
					if strings.HasSuffix(k, "srcset") {
						v, _, _ = strings.Cut(strings.TrimSpace(strings.Split(v+",", ",")[0]), " ")
					}
					if l := d.Link(v); l != "" {
						return l
					}
				}
			}
		}
		return ""
	case "date":
		for x := n; x != nil; x = next(x, n) {
			if x.Type == html.ElementNode && x.Data == "time" && strings.TrimSpace(attr(x, "datetime")) != "" {
				return squeeze(attr(x, "datetime"), 60)
			}
		}
	}
	switch n.Data {
	case "meta":
		return squeeze(attr(n, "content"), 2000)
	case "input":
		if t := strings.ToLower(attr(n, "type")); t == "password" {
			return ""
		}
		return squeeze(attr(n, "value"), 2000)
	case "img":
		return squeeze(attr(n, "alt"), 2000)
	}
	return Text(n)
}

// anchor finds the link that an element is, holds or stands in.
func anchor(n *html.Node) *html.Node {
	for x := n; x != nil; x = next(x, n) {
		if x.Type == html.ElementNode && (x.Data == "a" || x.Data == "area" || x.Data == "link") && has(x, "href") {
			return x
		}
	}
	for p := n.Parent; p != nil && p.Type == html.ElementNode; p = p.Parent {
		if p.Data == "a" && has(p, "href") {
			return p
		}
	}
	return nil
}

// Place describes exactly where an element stands.
func (d *Doc) Place(n *html.Node) string {
	parts := []string{}
	for ; n != nil && n.Type == html.ElementNode && n.Data != "html"; n = n.Parent {
		p := n.Data
		if at, of := d.among(n); of > 1 {
			p += ":nth(" + strconv.Itoa(at) + ")"
		}
		parts = append([]string{p}, parts...)
	}
	return strings.Join(parts, " > ")
}

// among counts an element among its neighbours with the same tag.
func (d *Doc) among(n *html.Node) (at, of int) {
	i, ok := d.num[n]
	if !ok {
		return 1, 1
	}
	return int(d.at[i]), int(d.of[i])
}

// NeedsScript reports whether the page is almost empty until a browser runs its programs.
func (d *Doc) NeedsScript() bool { return d.Scripts > 0 && d.Letters < 250 }

// Outline lists the elements that carry text of their own.
func (d *Doc) Outline(limit int) []*html.Node {
	out := []*html.Node{}
	for _, n := range d.Nodes {
		if len(out) >= limit {
			break
		}
		if silent(n) || hiddenIn(n) {
			continue
		}
		own := false
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.TextNode && strings.TrimSpace(c.Data) != "" {
				own = true
				break
			}
		}
		if own || n.Data == "img" {
			out = append(out, n)
		}
	}
	return out
}

// Trim cuts a text to n letters.
func Trim(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
