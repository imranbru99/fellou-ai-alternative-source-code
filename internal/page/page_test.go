package page

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

func doc(t *testing.T, s string) *Doc {
	t.Helper()
	d, err := Parse(s, "https://shop.example/list/")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func one(t *testing.T, d *Doc, s string) *html.Node {
	t.Helper()
	m := d.Holding(s)
	if len(m) == 0 {
		t.Fatalf("%q is not on the page", s)
	}
	return m[0]
}

func texts(ns []*html.Node) string {
	out := []string{}
	for _, n := range ns {
		out = append(out, Text(n))
	}
	return strings.Join(out, "|")
}

const cards = `<body><nav><ul><li><a href="/">Home</a></li><li><a href="/all">All</a></li></ul></nav><main><h1>Seeds</h1><div class="grid css-1x9ab2">
<article class="card first"><h3 class="card__name"><a href="p/1">Kale</a></h3><p class="price sale">3,20 €</p><span>5 g</span><span>Bed 1</span></article>
<article class="card"><h3 class="card__name"><a href="p/2">Leek</a></h3><p class="price">2,10 €</p><span>3 g</span><span>Bed 2</span></article>
<article class="card odd"><h3 class="card__name"><a href="p/3">Pea</a></h3><span>9 g</span><span>Bed 3</span></article>
<article class="card"><h3 class="card__name"><a href="p/4">Bean</a></h3><p class="price">1,90 €</p><span>7 g</span><span>Bed 4</span></article></div>
<a class="more" rel="next" href="?page=2">Older ›</a></main></body>`

func TestSimilarCards(t *testing.T) {
	d := doc(t, cards)
	g := d.Similar([]*html.Node{one(t, d, "Kale")})
	if len(g) == 0 || texts(g[0].Nodes) != "Kale|Leek|Pea|Bean" {
		t.Fatalf("names: %v", g)
	}
	rows := d.Entries(g[0].Nodes)
	if rows == nil || len(rows.Nodes) != 4 || rows.Rule.String() != "article.card" {
		t.Fatalf("entries: %+v", rows)
	}
	p := d.Similar([]*html.Node{one(t, d, "3,20 €")})
	if texts(p[0].Nodes) != "3,20 €|2,10 €|1,90 €" || strings.Contains(p[0].Rule.String(), "sale") {
		t.Fatalf("prices: %s %s", texts(p[0].Nodes), p[0].Rule)
	}
	in := d.Inside(rows.Nodes, rows.Nodes[0], one(t, d, "3,20 €"))
	if len(in) == 0 || in[0].Found != 3 || in[0].Rule.String() != "p.price" {
		t.Fatalf("price in entry: %+v %s", in, in[0].Rule)
	}
	in = d.Inside(rows.Nodes, rows.Nodes[0], one(t, d, "Bed 1"))
	got := []string{}
	for _, r := range rows.Nodes {
		got = append(got, texts(d.Find(in[0].Rule, r, 1)))
	}
	if strings.Join(got, "|") != "Bed 1|Bed 2|Bed 3|Bed 4" {
		t.Fatalf("second span: %s %v", in[0].Rule, got)
	}
	// two examples say more than one
	two := d.Similar([]*html.Node{one(t, d, "Leek"), one(t, d, "Bean")})
	if texts(two[0].Nodes) != "Kale|Leek|Pea|Bean" {
		t.Fatalf("two examples: %s", texts(two[0].Nodes))
	}
	if n := d.NextLink(nil); n == nil || n.Rule.String() != `a[rel="next"]` {
		t.Fatalf("next: %+v", n)
	}
	if d.Take(one(t, d, "Pea"), "link") != "https://shop.example/list/p/3" {
		t.Fatal("relative link")
	}
	if n := d.Name(one(t, d, "Kale").Parent, nil, ""); n != "Name" {
		t.Fatal(n)
	}
}

func TestTable(t *testing.T) {
	d := doc(t, `<table id="plan"><tr><th>Day</th><th>Title</th><th>Seats</th></tr><tr><td>1</td><td>Alpha</td><td>20</td></tr><tr><td>2</td><td>Beta</td><td>31</td></tr><tr><td>3</td><td>Gamma</td><td>8</td></tr></table>`)
	n := one(t, d, "Beta")
	g := d.Similar([]*html.Node{n})
	if texts(g[0].Nodes) != "Alpha|Beta|Gamma" {
		t.Fatalf("%s %s", g[0].Rule, texts(g[0].Nodes))
	}
	rows := d.Entries(g[0].Nodes)
	if rows == nil || len(rows.Nodes) < 3 || rows.Nodes[0].Data != "tr" {
		t.Fatalf("%+v", rows)
	}
	in := d.Inside(rows.Nodes, Row(rows.Nodes, n), n)
	if d.Name(n, in[0].Rule, "") != "Title" {
		t.Fatal(d.Name(n, in[0].Rule, ""))
	}
}

func TestNamedValues(t *testing.T) {
	d := doc(t, `<dl><dt>Weight</dt><dd>5 g</dd><dt>Sow</dt><dd><b>March</b></dd></dl><ul><li>Height: 40 cm</li><li>Colour: red</li></ul><table><tr><td>Origin</td><td>Crete</td></tr><tr><td>Year</td><td>2026</td></tr></table>`)
	for want, rule := range map[string]string{"5 g": `dt:text("Weight") + dd`, "Crete": `td:text("Origin") + td`, "Height: 40 cm": `li:label("Height:")`} {
		p := d.Inside([]*html.Node{nil}, nil, one(t, d, want))
		if len(p) == 0 || p[0].Rule.String() != rule {
			t.Fatalf("%s: %+v", want, p)
		}
	}
	// the same rule on a page where the order is different
	o := doc(t, `<dl><dt>Sow</dt><dd>May</dd><dt>Packed</dt><dd>2025</dd><dt>Weight</dt><dd>9 g</dd></dl>`)
	r, _ := ParseRule(`dt:text("Weight") + dd`)
	if texts(o.Find(r, nil, 0)) != "9 g" {
		t.Fatal("rule by name")
	}
}

func TestRules(t *testing.T) {
	for _, s := range []string{`article.card > h3:nth(2) a`, `dt:text("A \"b\" ü") + dd`, `#main [data-x="1 2"] *`, `> li`, `a[rel="next"]`, `li:label("Höhe:")`} {
		r, err := ParseRule(s)
		if err != nil || r.String() != s {
			t.Fatalf("%s: %v %v", s, r, err)
		}
	}
	for _, s := range []string{"", "+ a", "a >", "a:nth(0)", "a:hover", `a:text("x`, "a,b", "a[", "..x", strings.Repeat("a ", 40), "a ~ b", "a:text()"} {
		if r, err := ParseRule(s); err == nil {
			t.Fatalf("%q was accepted as %s", s, r)
		}
	}
}

func TestExpensiveRule(t *testing.T) {
	d := doc(t, strings.Repeat("<div>", 500)+strings.Repeat("<p>x</p>", 20000))
	r, _ := ParseRule("div div div div div div div div div div span + p")
	st := time.Now()
	d.Find(r, nil, 0)
	big := doc(t, "<ul>"+strings.Repeat(`<li class="a b c d"><b class="x y">n</b> <i class="z">1</i></li>`, 30000)+"</ul>")
	g := big.Similar([]*html.Node{big.Holding("n")[0]})
	big.Entries(g[0].Nodes)
	if took := time.Since(st); took > 12*time.Second {
		t.Fatalf("took %s", took)
	} else {
		t.Log(took)
	}
}

func TestNumbers(t *testing.T) {
	for _, c := range []struct{ in, format, lang, want string }{
		{"€ 1.234,56", Auto, "en", "1234.56"}, {"1,234.56 USD", Auto, "de", "1234.56"}, {"1 234,5 zł", Auto, "pl", "1234.5"}, {"1\u202f234\u00a0567,8", Auto, "fr", "1234567.8"}, {"CHF 1'234.50", Auto, "de-ch", "1234.5"},
		{"1.234", Auto, "de", "1234"}, {"1.234", Auto, "en", "1.234"}, {"1,234", Auto, "en", "1234"}, {"1,234", Auto, "de", "1.234"}, {"1.234", Comma, "en", "1234"}, {"0,500 kg", Auto, "en", "0.5"},
		{"-12.5 °C", Auto, "", "-12.5"}, {"− 3", Auto, "", "-3"}, {"10-20", Auto, "", "10"}, {"Size 4 - 6", Auto, "", "4"}, {"12,34,567", Auto, "en-in", "1234567"}, {"١٢٣٫٥", Auto, "ar", "123.5"}, {"৳ ১,২৫০.৭৫", Auto, "bn", "1250.75"}, {"3,20 €", Auto, "", "3.2"}, {"-€5.00", Auto, "", "-5"}, {"007", Auto, "", "7"}, {"5.", Auto, "", "5"},
	} {
		if v, _, ok := Number(c.in, c.format, c.lang); !ok || v != c.want {
			t.Errorf("%q %s %s: %q, want %q", c.in, c.format, c.lang, v, c.want)
		}
	}
	for _, s := range []string{"", "none", "1.2.3", "1,2,3"} {
		if v, _, ok := Number(s, Auto, ""); ok {
			t.Errorf("%q became %q", s, v)
		}
	}
	if _, sure, _ := Number("1.234", Auto, "de"); sure {
		t.Error("1.234 is not sure")
	}
	if l, ok := Less("9.5", "10"); !l || !ok {
		t.Error("9.5 < 10")
	}
}

func TestDates(t *testing.T) {
	for _, c := range []struct{ in, order, lang, want string }{
		{"12 March 2026", "", "en", "2026-03-12"}, {"March 12, 2026 at 7:30 pm", "", "en", "2026-03-12 19:30"}, {"Do, 12. März 2026, 19:30 Uhr", "", "de", "2026-03-12 19:30"}, {"1er août 2026", "", "fr", "2026-08-01"}, {"12.03.2026", "", "en", "2026-03-12"}, {"03/12/2026", "", "en-us", "2026-03-12"}, {"03/12/2026", "", "en-gb", "2026-12-03"}, {"03/12/2026", "mdy", "", "2026-03-12"}, {"25/12/26", "", "", "2026-12-25"}, {"2026-03-12T19:30:00Z", "", "", "2026-03-12 19:30"}, {"১২ মার্চ ২০২৬", "", "bn", "2026-03-12"}, {"3 de abril de 2026", "", "es", "2026-04-03"}, {"12 KASIM 2026", "", "tr", "2026-11-12"}, {"2026年3月12日", "", "ja", "2026-03-12"},
	} {
		if v, _, ok := Date(c.in, c.order, c.lang); !ok || v != c.want {
			t.Errorf("%q: %q, want %q", c.in, v, c.want)
		}
	}
	for _, s := range []string{"31.02.2026", "2026-13-40", "March 2026", "soon", "1.2.3", "42/42/2026"} {
		if v, _, ok := Date(s, "", ""); ok {
			t.Errorf("%q became %q", s, v)
		}
	}
	if _, sure, _ := Date("03/04/2026", "", "en"); sure {
		t.Error("03/04 on an English page is not sure")
	}
}

func TestCase(t *testing.T) {
	// Ⱥ has two bytes, its small form has three. İ becomes two letters.
	if v := Tidy("ȺȺȺ Price: 12 €", "price:", "€"); v != "12" {
		t.Fatalf("%q", v)
	}
	if v := Tidy("İİ from 5 to 6", "FROM", "TO"); v != "5" {
		t.Fatalf("%q", v)
	}
	if Fold("  ÉCOLE  x") != "école x" {
		t.Fatal(Fold("  ÉCOLE  x"))
	}
	d := doc(t, "<p>Ⱥ: long</p><p>B: c</p>")
	r, _ := ParseRule(`p:label("ⱥ:")`)
	if len(d.Find(r, nil, 0)) != 1 {
		t.Fatal("label with another case")
	}
}

func TestDecode(t *testing.T) {
	for _, c := range []struct{ body, ct, want string }{
		{"caf\xe9", "text/html; charset=iso-8859-1", "café"}, {"caf\xe9", "text/html; charset=utf-8", "café"}, {"caf\xe9", "", "café"}, {"café", "text/html; charset=iso-8859-1", "café"},
		{"<meta charset=windows-1251>\xcf\xf0\xe8", "text/html", "<meta charset=windows-1251>При"}, {"\xef\xbb\xbfok", "", "ok"}, {"\xff\xfea\x00b\x00", "", "ab"}, {"<meta charset=shift_jis>\x93\xfa\x96\x7b", "", "<meta charset=shift_jis>日本"}, {"a\x00b", "text/html; charset=nonsense", "ab"},
	} {
		if v := Decode([]byte(c.body), c.ct); v != c.want {
			t.Errorf("%q %s: %q, want %q", c.body, c.ct, v, c.want)
		}
	}
}

func TestBroken(t *testing.T) {
	for _, s := range []string{"", "<", "<div", "<table><td><table><tr><b>x", strings.Repeat("<div><table>", 5000), strings.Repeat("<b><i>", 3000) + "x", "<svg><title>x</title><script>alert(1)</script></svg>", "<plaintext><li>", "<select><option>a<script>b", "\x00<a href=\x00>"} {
		d, err := Parse(s, "http://a.example/")
		if err != nil {
			continue // said clearly, not a crash
		}
		d.Copy(1 << 20)
		for _, n := range d.Outline(50) {
			d.Similar([]*html.Node{n})
			d.Inside([]*html.Node{nil}, nil, n)
		}
	}
}

func TestLinks(t *testing.T) {
	d := doc(t, `<base href="/deep/x/"><base href="https://evil.example/"><a href="a b?q=1#frag">1</a><a href=" java
script:alert(1)">2</a><a href="//cdn.example/z">3</a><a href="http://u:p@h.example/">4</a><a href="data:text/html,x">5</a><a href="http://[::1">6</a>`)
	got := []string{}
	for _, n := range d.Nodes {
		if n.Data == "a" {
			got = append(got, d.Take(n, "link"))
		}
	}
	want := []string{"https://shop.example/deep/x/a%20b?q=1", "", "https://cdn.example/z", "", "", ""}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatal(got)
	}
}

func TestCopyIsHarmless(t *testing.T) {
	d := doc(t, `<body onload=x()><script>alert(1)</script><style>@import "//x"</style><img src=x onerror=alert(1) alt='"><script>q'><a href="javascript:x" style="position:fixed" data-n="9">go</a><iframe srcdoc="<script>1</script>"></iframe><svg onload=1><text>t</text></svg><noscript><img src=y onerror=z></noscript><form action=/x><input value=secret type=password></form><xmp><script>1</script></xmp><textarea></textarea><script>2</script></textarea><custom-tag onclick=1>c</custom-tag>&lt;script&gt;`)
	c := strings.ToLower(d.Copy(1 << 20))
	for _, bad := range []string{"<script", "onerror=", "onload", "onclick", "javascript:", "style=", "src", "<img", "<iframe", "<svg", "<form", "<input", "secret", "href", "@import"} {
		if strings.Contains(strings.ReplaceAll(c, "&lt;script", ""), bad) {
			t.Errorf("%s in %s", bad, c)
		}
	}
}

func TestRobots(t *testing.T) {
	r := ParseRobots("Disallow: /ignored\nUser-agent: other\nUser-agent: WayleaveBot/2.0\nDisallow: /a\nAllow: /a/b\nSitemap: x\nDisallow: /*.pdf$\nCrawl-delay: 2.5\n\nuser-agent: *\nDisallow: /\n\nUser-agent: wayleavebot # again\nDisallow: /caf%C3%A9\nDisallow:", "WayleaveBot")
	for p, want := range map[string]bool{"/": true, "/a": false, "/a/b": true, "/x.pdf": false, "/x.pdf?y": true, "/café": false, "/caf%c3%a9/x": false, "/ignored": true, "": true} {
		if r.Allowed(p) != want {
			t.Errorf("%s should be %v", p, want)
		}
	}
	if r.Delay != 2500*time.Millisecond {
		t.Error(r.Delay)
	}
	if ParseRobots("User-agent: way\nDisallow: /", "WayleaveBot").Allowed("/") != true {
		t.Error("a shorter name is another program")
	}
	if ParseRobots("User-agent: *\r\nDisallow: /", "WayleaveBot").Allowed("/x") {
		t.Error("everyone")
	}
	if !ParseRobots("<html>not found</html>", "WayleaveBot").Allowed("/x") {
		t.Error("nonsense")
	}
}

func TestPersonal(t *testing.T) {
	for v, want := range map[string]bool{"mara@harbour.example": true, "mara [at] harbour.example": true, "+49 40 123 456 78": true, "Tel. 040 123456": true, "1 234 567": false, "2026-03-12": false, "3,20 €": false, "12.03.2026 19:30": false, "ISBN 978-3-16-148410-0": false} {
		if (Personal("Value", v) != "") != want {
			t.Errorf("%q: %q", v, Personal("Value", v))
		}
	}
}
