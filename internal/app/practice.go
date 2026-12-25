package app

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Practice sites live inside this program. They are invented, end in .example and are never asked over the network.
const (
	seeds   = "fernhill-seeds.example"
	hall    = "kanalhaus.example"
	harbour = "harbour-notices.example"
)

type edition struct{}

// asEdition shows the practice sites as they were n days ago.
func asEdition(c context.Context, n int) context.Context { return context.WithValue(c, edition{}, n) }

func editionOf(q *http.Request) int {
	if n, ok := q.Context().Value(edition{}).(int); ok {
		return n
	}
	return 0
}

func practiceList() []Row {
	return []Row{
		{"address": "https://" + seeds + "/seeds", "name": "Fernhill Seeds", "about": "A shop: three list pages, a page for each packet, prices that move a little."},
		{"address": "https://" + hall + "/programm", "name": "Kanalhaus", "about": "A German programme as a table: dates in words and prices with a comma."},
		{"address": "https://" + harbour + "/notices", "name": "Harbour Notices", "about": "A notice board with contact details, and a part that robots.txt closes."},
	}
}

func practiceSites() map[string]http.Handler {
	return map[string]http.Handler{seeds: http.HandlerFunc(seedShop), hall: http.HandlerFunc(kanalhaus), harbour: http.HandlerFunc(harbourBoard)}
}

var links = regexp.MustCompile(`href="(/[^"]*)"`)

// prefixed keeps the links of a practice site working when a person opens it in the browser.
type prefixed struct {
	http.ResponseWriter
	host string
}

func (p *prefixed) Write(b []byte) (int, error) {
	_, err := p.ResponseWriter.Write(links.ReplaceAll(b, []byte(`href="/practice/`+p.host+`$1"`)))
	return len(b), err
}

func sheet(w http.ResponseWriter, lang, title, style, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="%s"><head><meta charset="utf-8"><title>%s</title><style>body{font:16px/1.5 Georgia,serif;max-width:900px;margin:0 auto;padding:24px;color:#222}a{color:inherit}ul{list-style:none;padding:0}table{border-collapse:collapse;width:100%%}td,th{text-align:left;padding:8px;border-bottom:1px solid #ccc}%s</style></head><body>%s</body></html>`, lang, html.EscapeString(title), style, body)
}

func robots(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, text)
}

type packet struct {
	name, latin, sow, kind string
	grams, days, pence     int
}

var packets = []packet{
	{"Black kale", "Brassica oleracea", "April to June", "Leaf", 2, 70, 295}, {"Winter leek", "Allium porrum", "March to April", "Allium", 3, 120, 260}, {"Sugar pea", "Pisum sativum", "March to May", "Legume", 45, 75, 340}, {"Broad bean", "Vicia faba", "February to April", "Legume", 60, 95, 365},
	{"Red onion", "Allium cepa", "March to April", "Allium", 4, 110, 245}, {"Spring onion", "Allium fistulosum", "March to July", "Allium", 3, 65, 210}, {"Chard, mixed colours", "Beta vulgaris", "April to July", "Leaf", 8, 60, 285}, {"Beetroot, round", "Beta vulgaris", "April to July", "Root", 12, 85, 240},
	{"Carrot, early", "Daucus carota", "March to June", "Root", 2, 90, 225}, {"Parsnip", "Pastinaca sativa", "March to May", "Root", 5, 140, 255}, {"Radish, French", "Raphanus sativus", "March to August", "Root", 10, 28, 195}, {"Turnip, white", "Brassica rapa", "April to August", "Root", 6, 55, 215},
	{"Butterhead lettuce", "Lactuca sativa", "March to July", "Leaf", 1, 62, 235}, {"Lamb's lettuce", "Valerianella locusta", "July to September", "Leaf", 4, 80, 250}, {"Rocket", "Eruca vesicaria", "March to August", "Leaf", 3, 35, 199}, {"Spinach, summer", "Spinacia oleracea", "March to June", "Leaf", 20, 45, 230},
	{"Courgette, striped", "Cucurbita pepo", "April to May", "Fruit", 3, 60, 320}, {"Pumpkin, small", "Cucurbita maxima", "April to May", "Fruit", 4, 105, 355}, {"Tomato, plum", "Solanum lycopersicum", "February to April", "Fruit", 1, 85, 330}, {"Cucumber, short", "Cucumis sativus", "April to May", "Fruit", 1, 65, 345},
	{"Coriander", "Coriandrum sativum", "April to July", "Herb", 6, 50, 199}, {"Flat parsley", "Petroselinum crispum", "March to July", "Herb", 3, 80, 205}, {"Dill", "Anethum graveolens", "April to June", "Herb", 5, 55, 199}, {"Sweet basil", "Ocimum basilicum", "March to June", "Herb", 1, 60, 225},
}

func code(i int) string { return "FH-" + strconv.Itoa(1100+i*7) }

// shelfOf is the shop on a day: prices move, one packet goes, another comes back.
func shelfOf(ago int) (list []int, price map[int]int, sold map[int]bool) {
	price, sold = map[int]int{}, map[int]bool{}
	for i, p := range packets {
		price[i] = p.pence
		switch {
		case ago > 0 && i == 21, ago == 0 && i == 5: // flat parsley came back, spring onion went
			continue
		}
		list = append(list, i)
	}
	if ago == 0 {
		price[2], price[8], price[18] = 310, 245, 349
	}
	sold[16], sold[13] = true, ago > 0
	return list, price, sold
}

func seedShop(w http.ResponseWriter, q *http.Request) {
	list, price, sold := shelfOf(editionOf(q))
	const style = `.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(200px,1fr));gap:18px}.packet{border:1px solid #cfd8c6;padding:14px;border-radius:4px}.packet h2{font-size:1.05em;margin:0 0 6px}.cost{font-weight:bold}.gone{color:#a33}nav a{margin-right:14px}dt{font-weight:bold}`
	head := `<header><p><a href="/">Fernhill Seeds</a></p><nav><a href="/seeds">All seeds</a><a href="/delivery">Delivery</a></nav></header>`
	const foot = `<footer><p>Fernhill Seeds is an invented shop for practising with Wayleave.</p></footer>`
	switch p := q.URL.Path; {
	case p == "/robots.txt":
		robots(w, "User-agent: *\nDisallow: /basket\n")
	case p == "/" || p == "/delivery":
		sheet(w, "en-GB", "Fernhill Seeds", style, head+`<main><h1>Open-pollinated seeds in small packets</h1><p>Look at <a href="/seeds">all seeds</a>. We post on Tuesdays and Fridays.</p></main>`+foot)
	case p == "/seeds":
		n, _ := strconv.Atoi(q.URL.Query().Get("page"))
		n = max(n, 1)
		const per = 8
		from := (n - 1) * per
		if from >= len(list) {
			w.WriteHeader(404)
			return
		}
		var b strings.Builder
		fmt.Fprintf(&b, `%s<main><h1>All seeds</h1><p class="count">%d packets, page %d</p><div class="grid">`, head, len(list), n)
		for _, i := range list[from:min(from+per, len(list))] {
			x, tag := packets[i], ""
			cost := fmt.Sprintf(`<p class="cost">£%d.%02d</p>`, price[i]/100, price[i]%100)
			if sold[i] {
				tag, cost = ` soldout`, `<p class="gone">Sold out</p>`
			}
			fmt.Fprintf(&b, `<article class="packet%s"><h2><a href="/seeds/%s">%s</a></h2><p class="latin"><i>%s</i></p>%s</article>`, tag, strings.ToLower(code(i)), html.EscapeString(x.name), x.latin, cost)
		}
		b.WriteString(`</div><p class="pages">`)
		if n > 1 {
			fmt.Fprintf(&b, `<a href="/seeds?page=%d" rel="prev">Previous</a> `, n-1)
		}
		if from+per < len(list) {
			fmt.Fprintf(&b, `<a href="/seeds?page=%d" rel="next">Next page</a>`, n+1)
		}
		sheet(w, "en-GB", "All seeds, Fernhill Seeds", style, b.String()+`</p></main>`+foot)
	case strings.HasPrefix(p, "/seeds/"):
		for _, i := range list {
			if strings.ToLower(code(i)) == strings.TrimPrefix(p, "/seeds/") {
				x := packets[i]
				stock := "In stock"
				if sold[i] {
					stock = "Sold out"
				}
				sheet(w, "en-GB", x.name+", Fernhill Seeds", style, fmt.Sprintf(`%s<main><h1>%s</h1><p><i>%s</i></p><dl><dt>Article</dt><dd>%s</dd><dt>Group</dt><dd>%s</dd><dt>Contents</dt><dd>%d g</dd><dt>Sow</dt><dd>%s</dd><dt>Days to harvest</dt><dd>%d</dd><dt>Availability</dt><dd>%s</dd></dl><p><a href="/seeds">Back to all seeds</a></p></main>%s`, head, html.EscapeString(x.name), x.latin, code(i), x.kind, x.grams, x.sow, x.days, stock, foot))
				return
			}
		}
		w.WriteHeader(404)
	default:
		w.WriteHeader(404)
	}
}

func kanalhaus(w http.ResponseWriter, q *http.Request) {
	const style = `th{background:#eee}`
	switch q.URL.Path {
	case "/robots.txt":
		robots(w, "User-agent: *\nCrawl-delay: 2\nDisallow: /intern\n")
	case "/", "/programm":
		shows := [][4]string{
			{"Do, 4. März 2027, 19:30 Uhr", "Nachtfähre", "Lesung", "9,00 €"}, {"Sa, 6. März 2027, 20:00 Uhr", "Trio Wattwerk", "Konzert", "18,50 €"}, {"Mi, 10. März 2027, 18:00 Uhr", "Offene Werkstatt", "Mitmachen", "0,00 €"}, {"Fr, 12. März 2027, 20:00 Uhr", "Die Schleusenwärterin", "Theater", "22,00 €"},
			{"So, 14. März 2027, 11:00 Uhr", "Matinee am Kanal", "Konzert", "14,00 €"}, {"Do, 18. März 2027, 19:30 Uhr", "Brückenbau im Bild", "Vortrag", "6,50 €"}, {"Sa, 20. März 2027, 20:00 Uhr", "Chor der Binnenschiffer", "Konzert", "16,00 €"}, {"Fr, 26. März 2027, 20:00 Uhr", "Die Schleusenwärterin", "Theater", "22,00 €"},
			{"Do, 1. April 2027, 19:30 Uhr", "Karten und Irrtümer", "Vortrag", "6,50 €"}, {"Sa, 3. April 2027, 20:00 Uhr", "Großes Jahreskonzert", "Konzert", "1.250,00 €"},
		}
		if editionOf(q) > 0 {
			shows[4][3], shows = "12,00 €", shows[:9]
		}
		var b strings.Builder
		b.WriteString(`<h1>Programm im Frühjahr</h1><p>Der letzte Preis gilt für eine ganze Loge.</p><table class="programm"><tr><th>Termin</th><th>Titel</th><th>Art</th><th>Eintritt</th></tr>`)
		for _, s := range shows {
			fmt.Fprintf(&b, `<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>`, s[0], s[1], s[2], s[3])
		}
		sheet(w, "de", "Programm, Kanalhaus", style, b.String()+`</table><p>Das Kanalhaus ist erfunden und dient zum Üben mit Wayleave.</p>`)
	default:
		w.WriteHeader(404)
	}
}

func harbourBoard(w http.ResponseWriter, q *http.Request) {
	const style = `.notice{border-left:4px solid #2a6f86;padding:4px 14px;margin:18px 0}`
	notices := [][5]string{
		{"HN 41", "Dredging at the north quay", "8 February 2027", "North quay", "Ines Falk, dredging@harbour-notices.example"}, {"HN 42", "Bridge closed at night", "10 February 2027", "Swing bridge", "Tomas Reed, bridge@harbour-notices.example"}, {"HN 43", "New depth marks", "15 February 2027", "Inner basin", "Ines Falk, dredging@harbour-notices.example"},
		{"HN 44", "Slipway free again", "17 February 2027", "West slipway", "Mona Adler, moorings@harbour-notices.example"}, {"HN 45", "Regatta weekend", "27 February 2027", "Outer harbour", "Mona Adler, moorings@harbour-notices.example"}, {"HN 46", "Water supply on pontoon C", "1 March 2027", "Pontoon C", "Tomas Reed, bridge@harbour-notices.example"},
	}
	switch q.URL.Path {
	case "/robots.txt":
		robots(w, "User-agent: *\nDisallow: /crew\n")
	case "/", "/notices":
		var b strings.Builder
		b.WriteString(`<h1>Notices to boats</h1><p>The part for <a href="/crew">the crew</a> is not for programs.</p>`)
		if editionOf(q) > 0 { // the board before it got a new look
			b.WriteString(`<div class="board">`)
			for _, n := range notices {
				fmt.Fprintf(&b, `<div class="notice"><h2>%s</h2><p class="number">%s</p><p class="valid">From %s</p><p class="where">%s</p><p class="contact">%s</p></div>`, n[1], n[0], n[2], n[3], n[4])
			}
			b.WriteString(`</div>`)
		} else {
			b.WriteString(`<ul class="feed">`)
			for _, n := range notices {
				fmt.Fprintf(&b, `<li class="entry notice"><p class="meta"><span class="ref">%s</span> <time datetime="%s">%s</time></p><h3>%s</h3><p class="place">%s</p><p class="contact">%s</p></li>`, n[0], isoDay(n[2]), n[2], n[1], n[3], n[4])
			}
			b.WriteString(`</ul>`)
		}
		sheet(w, "en-GB", "Notices, Harbour Notices", style, b.String()+`<p>This harbour is invented for practising with Wayleave.</p>`)
	case "/crew":
		sheet(w, "en-GB", "Crew", style, `<h1>Crew only</h1><p>robots.txt asks programs to stay away from here.</p>`)
	default:
		w.WriteHeader(404)
	}
}

func isoDay(s string) string {
	t, err := time.Parse("2 January 2006", s)
	if err != nil {
		return ""
	}
	return t.Format("2006-01-02")
}

func seedSpec() Spec {
	return Spec{
		Start: []string{"https://" + seeds + "/seeds"}, Entries: "article.packet", Next: `a[rel="next"]`, Pages: 5, Follow: "h2 a", Max: 200, Key: "c5", LastID: 7,
		Cols: []Col{
			{ID: "c1", Name: "Name", From: "entry", Rule: "h2 a", Take: "text", Kind: "text", Seen: 100}, {ID: "c2", Name: "Price", From: "entry", Rule: "p.cost", Take: "text", Kind: "number", Seen: 95}, {ID: "c5", Name: "Article", From: "inner", Rule: `dt:text("Article") + dd`, Take: "text", Kind: "text", Seen: 100},
			{ID: "c3", Name: "Sow", From: "inner", Rule: `dt:text("Sow") + dd`, Take: "text", Kind: "text", Seen: 100}, {ID: "c4", Name: "Days", From: "inner", Rule: `dt:text("Days to harvest") + dd`, Take: "text", Kind: "number", Seen: 100}, {ID: "c6", Name: "Availability", From: "inner", Rule: `dt:text("Availability") + dd`, Take: "text", Kind: "text", Seen: 100},
		},
	}
}

func hallSpec() Spec {
	return Spec{
		Start: []string{"https://" + hall + "/programm"}, Entries: "table.programm > tbody > tr", Pages: 1, Max: 200, LastID: 4,
		Cols: []Col{{ID: "c1", Name: "Termin", From: "entry", Rule: "td:nth(1)", Take: "text", Kind: "date", Seen: 90}, {ID: "c2", Name: "Titel", From: "entry", Rule: "td:nth(2)", Take: "text", Kind: "text", Seen: 90}, {ID: "c3", Name: "Art", From: "entry", Rule: "td:nth(3)", Take: "text", Kind: "text", Seen: 90}, {ID: "c4", Name: "Eintritt", From: "entry", Rule: "td:nth(4)", Take: "text", Kind: "number", Seen: 90}},
		Key:  "c1",
	}
}

func boardSpec() Spec {
	return Spec{
		Start: []string{"https://" + harbour + "/notices"}, Entries: "div.board > div.notice", Pages: 1, Max: 200, LastID: 4, Key: "c1",
		Cols: []Col{{ID: "c1", Name: "Number", From: "entry", Rule: "p.number", Take: "text", Kind: "text", Seen: 100}, {ID: "c2", Name: "Notice", From: "entry", Rule: "h2", Take: "text", Kind: "text", Seen: 100}, {ID: "c3", Name: "Valid from", From: "entry", Rule: "p.valid", Take: "text", Kind: "date", After: "From", Seen: 100}, {ID: "c4", Name: "Where", From: "entry", Rule: "p.where", Take: "text", Kind: "text", Seen: 100}},
	}
}

// starters are templates that come with the program. They fit the practice sites, so every step can be tried.
func starters() []Row {
	row := func(id, name, about, address string, sp Spec) Row {
		return Row{"id": id, "name": name, "about": about, "site": siteOf(address), "address": address, "spec": sp.text()}
	}
	return []Row{
		row("shop", "List with a page for each entry", "Names and prices from the list, details from each entry's own page, and all following pages.", "https://"+seeds+"/seeds", seedSpec()),
		row("table", "Table with dates and prices", "Lines of an HTML table. Dates in words and prices with a comma become values that can be sorted.", "https://"+hall+"/programm", hallSpec()),
	}
}
