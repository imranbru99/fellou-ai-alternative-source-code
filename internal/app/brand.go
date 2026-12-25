// Package app contains the product: routes through public pages, runs, reviews and exports.
package app

import "github.com/imranbru99/fellou-ai-alternative-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Wayleave", Tagline: "Show the way once, collect the table again and again",
	Description: "Wayleave collects tables from public web pages. You point at one or two examples, it finds the rest, repeats the route on a schedule, and every value remembers the page, the time and the place it came from. It runs on your own server.",
	Repo:        "https://github.com/imranbru99/fellou-ai-alternative-source-code",
	Features: []platform.Feature{
		{Icon: "check", Title: "Point at an example", Text: "Open a public address and click a name or a price on a harmless copy of the page. Wayleave proposes a rule and marks everything it finds before you accept it."},
		{Icon: "share", Title: "Follow, turn the page, stop", Text: "Go from a list to the page of each entry, on to the next pages up to your limit, and end when a condition is met."},
		{Icon: "layers", Title: "Clean values", Text: "Numbers and dates are read in many languages. 1.234,56 and 1,234.56 become the same number. Values with two meanings are marked for you."},
		{Icon: "file", Title: "Evidence for every cell", Text: "Open any value and see the page, the time, the exact place and what stood there, highlighted on the stored copy."},
		{Icon: "clock", Title: "Compare with last time", Text: "Each run is compared with the table that counts: new, changed with the old value, unchanged and gone."},
		{Icon: "shield", Title: "Says when a page has changed", Text: "A rule that finds nothing is reported and never becomes an empty table. You repair it by pointing at one example again."},
		{Icon: "users", Title: "Review before it counts", Text: "Exports only carry tables that a person accepted, or that stayed below the limit you allowed."},
		{Icon: "globe", Title: "A polite visitor", Text: "One request at a time for each site across the whole server, a pause in between, robots.txt and Retry-After respected, and an honest name in every request."},
		{Icon: "list", Title: "Your own lists", Text: "Add columns from a CSV list, keep only what is on it, or leave out what you already know."},
	},
	FAQ: []platform.QA{
		{Q: "Which websites can it read?", A: "Public pages that send their content as HTML. Wayleave does not sign in, does not fill in forms, does not buy anything and does not solve captchas. Pages that build themselves with JavaScript are recognised and named as such. There is no hidden browser that would run them."},
		{Q: "May I collect everything I can see?", A: "No. The terms of a site, copyright and the protection of personal data are your responsibility. Wayleave asks you to confirm that for each route, keeps your notes about a site, and warns you when a column looks like e-mail addresses or phone numbers."},
		{Q: "What about robots.txt?", A: "It is respected. The only exception is a site that belongs to you: the owner of a workspace can confirm that by typing its name. The confirmation is logged, and every page collected that way says so."},
		{Q: "Do I need a language model?", A: "No. Examples, rules, runs, comparison, repair and exports work without one. A connected model can turn a sentence into proposed steps. It only chooses example places by number, and you accept each step yourself."},
		{Q: "Can a page trick the program?", A: "The text of a page is only data. It cannot start anything or change a route. The copy you click on has no scripts, no pictures and no links of the original page."},
		{Q: "What happens when the site changes its layout?", A: "The run ends with a clear message that names the rule which finds nothing. The earlier table keeps counting until you repaired the route."},
		{Q: "Who can see my routes?", A: "Your team, unless you mark a route as “only me”. Then nobody else in the workspace sees it, not even the owner. Whoever runs the server can reach the database."},
		{Q: "Is this the Fellou browser?", A: "No. Wayleave is an independent project with its own code and has no connection to the makers of Fellou. It is a web application, not a browser."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Footpath", Blurb: "For one person with a few tables.", Limits: map[string]int64{"pages": 1500, "routes": 5, "lists": 3, "seats": 2, "ideas": 20}, Perks: []string{"5 routes", "1,500 pages a month", "3 own lists", "2 seats"}},
		{Key: "team", Name: "Bridleway", Blurb: "For a team that relies on its tables.", Price: 1900, Limits: map[string]int64{"pages": 40000, "routes": 60, "lists": 50, "seats": 12, "ideas": 500}, Perks: []string{"60 routes", "40,000 pages a month", "50 own lists", "12 seats"}},
		{Key: "org", Name: "Byway", Blurb: "For organisations with many sources.", Price: 7900, Limits: map[string]int64{"pages": -1, "routes": -1, "lists": -1, "seats": -1, "ideas": -1}, Perks: []string{"Unlimited routes", "Unlimited pages", "Unlimited lists", "Unlimited seats"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/routes", Label: "Routes", Icon: "share", Min: "viewer"}, {Href: "/app/walks", Label: "Runs", Icon: "play", Min: "viewer"}, {Href: "/app/templates", Label: "Templates", Icon: "layers", Min: "viewer"}, {Href: "/app/lists", Label: "Own lists", Icon: "list", Min: "viewer"}, {Href: "/app/sites", Label: "Site rules", Icon: "globe", Min: "viewer"},
	},
	Metrics:   map[string]string{"pages": "pages", "ideas": "proposals"},
	About:     []string{"A wayleave is the right to cross somebody else's land. It comes with manners: keep to the path, close the gate, do not come more often than agreed.", "Collecting from the web deserves the same manners. Wayleave walks one careful route, says its name, waits between two steps and turns back when a sign says no.", "The second half of the idea is trust in the result. A number without its source is a rumour, so each value keeps the page, the time and the place it came from."},
	DocsIntro: "Start routes, read the table that counts, and receive accepted tables on your own systems.",
}
