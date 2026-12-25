package page

import (
	"html"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"
)

// Copy writes the page again with its structure and text only. Tags come from a fixed list, no attribute of
// the page is taken over, and nothing in the copy loads anything. Each element carries its number.
func (d *Doc) Copy(limit int) string {
	var b strings.Builder
	type open struct {
		n   *xhtml.Node
		tag string
	}
	stack := []open{}
	closeTo := func(p *xhtml.Node) {
		for len(stack) > 0 && stack[len(stack)-1].n != p {
			b.WriteString("</" + stack[len(stack)-1].tag + ">")
			stack = stack[:len(stack)-1]
		}
	}
	for n := next(d.Root, d.Root); n != nil; {
		if b.Len() > limit {
			closeTo(nil)
			b.WriteString(`<p class="cut">The copy ends here. The page is longer.</p>`)
			return b.String()
		}
		p := n.Parent
		for p != nil && len(stack) > 0 && !onStack(p, stack[len(stack)-1].n) {
			b.WriteString("</" + stack[len(stack)-1].tag + ">")
			stack = stack[:len(stack)-1]
		}
		switch n.Type {
		case xhtml.TextNode:
			b.WriteString(html.EscapeString(n.Data))
		case xhtml.ElementNode:
			i, known := d.num[n]
			if silent(n) || !known {
				if n.Data != "head" {
					switch n.Data {
					case "iframe", "video", "audio", "canvas", "object":
						b.WriteString(`<span class="none">` + n.Data + ` left out</span>`)
					}
				}
				n = skip(n, d.Root)
				continue
			}
			tag, class, extra := shape(n)
			if tag == "" { // html and body
				n = next(n, d.Root)
				continue
			}
			b.WriteString("<" + tag + ` data-n="` + strconv.Itoa(i) + `"`)
			if class != "" {
				b.WriteString(` class="` + class + `"`)
			}
			b.WriteByte('>')
			b.WriteString(html.EscapeString(extra))
			if tag != "br" && tag != "hr" {
				stack = append(stack, open{n, tag})
			}
		}
		n = next(n, d.Root)
	}
	closeTo(nil)
	return b.String()
}

func onStack(p, top *xhtml.Node) bool {
	for ; p != nil; p = p.Parent {
		if p == top {
			return true
		}
	}
	return false
}

func shape(n *xhtml.Node) (tag, class, extra string) {
	switch n.Data {
	case "html", "body":
		return "", "", ""
	case "div", "section", "article", "main", "header", "footer", "nav", "aside", "h1", "h2", "h3", "h4", "h5", "h6", "p", "ul", "ol", "li", "dl", "dt", "dd", "table", "thead", "tbody", "tfoot", "tr", "td", "th", "caption", "span", "b", "strong", "i", "em", "small", "blockquote", "pre", "code", "br", "hr", "figure", "figcaption", "sub", "sup", "del", "ins", "mark", "time":
		return n.Data, "", ""
	case "a":
		if has(n, "href") {
			return "span", "link", ""
		}
		return "span", "", ""
	case "img":
		return "span", "pic", "Picture " + squeeze(attr(n, "alt"), 80)
	case "input", "select", "textarea":
		return "span", "field", "field"
	case "button":
		return "span", "press", ""
	case "form", "fieldset", "details", "summary", "center", "address", "hgroup", "search", "dialog", "option", "optgroup", "noscript", "menu":
		return "div", "", ""
	}
	return "span", "", ""
}
