package app

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/page"
)

func practicePage(t *testing.T, address string, ago int) *page.Doc {
	t.Helper()
	w := httptest.NewRecorder()
	q := httptest.NewRequest("GET", address, nil)
	h := practiceSites()[siteOf(address)]
	h.ServeHTTP(w, q.WithContext(asEdition(q.Context(), ago)))
	d, err := page.Parse(w.Body.String(), address)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestIncludedRoutesFit(t *testing.T) {
	for _, c := range []struct {
		sp   Spec
		ago  int
		want int
	}{{seedSpec(), 0, 8}, {hallSpec(), 0, 10}, {hallSpec(), 1, 9}, {boardSpec(), 1, 6}, {boardSpec(), 0, 0}} {
		if err := c.sp.check(); err != nil {
			t.Fatal(err)
		}
		d := practicePage(t, c.sp.Start[0], c.ago)
		found := 0
		for _, e := range c.sp.readList(d).entries {
			if len(e.cells) > 0 && e.cells[c.sp.Cols[0].ID].V != "" {
				found++
			}
		}
		if found != c.want {
			t.Errorf("%s, %d: %d entries, want %d", c.sp.Start[0], c.ago, found, c.want)
		}
	}
}

func TestSafe(t *testing.T) {
	for in, want := range map[string]string{"=1+1": "'=1+1", "+49 30 1": "'+49 30 1", "-12.5": "-12.5", "-a": "'-a", "@x": "'@x", " =1": "' =1", "\t=1": "'\t=1", "plain": "plain", "": "", "\rx": "'\rx", "2027-03-01": "2027-03-01"} {
		if got := safe(in); got != want {
			t.Errorf("safe(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOwnList(t *testing.T) {
	l, err := readOwnList("\ufeffName;Bed\n\"Carrot; early\";East 1\nİSTANBUL;South\n;none", "")
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := l.find("istanbul"); !ok || m["Bed"] != "South" {
		t.Error("a name in other letters is not found")
	}
	if m, _ := l.find("carrot; early"); m["Bed"] != "East 1" {
		t.Error("a quoted value is not found")
	}
	if _, ok := l.find(""); ok {
		t.Error("an empty value must not match")
	}
	for _, bad := range []string{"", "a,b", "a,a\n1,2", "a,\n1,2"} {
		if _, err := readOwnList(bad, ""); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if _, err := readOwnList("a,b\n1,2", "c"); err == nil {
		t.Error("an unknown column was accepted")
	}
}

// The answer of a model can only choose places. It cannot bring rules, addresses or other steps.
func TestIdeas(t *testing.T) {
	d := practicePage(t, "https://"+seeds+"/seeds", 0)
	num := func(s string) int { return d.Number(d.Holding(s)[0]) }
	answer := `Sure. {"columns":[{"name":"Name","examples":[` + itoa(num("Black kale")) + `,` + itoa(num("Sugar pea")) + `],"rule":"script"},{"name":"x","examples":[-1,99999]},{"name":"none","examples":[]}],"next":` + itoa(num("Next page")) + `,"follow":77777,"start":["http://10.0.0.1/"]}`
	is := readIdeas(answer, Spec{Start: []string{"https://" + seeds + "/seeds"}}, d)
	if len(is) != 2 || is[0].What != "column" || is[0].O.Count != 8 || is[1].What != "next" {
		t.Fatalf("%+v", is)
	}
	for _, bad := range []string{"", "no", "}{", `{"columns":"x"}`, `{"columns":[{"name":1}]}`} {
		if got := readIdeas(bad, Spec{}, d); len(got) != 0 {
			t.Errorf("%q gave %+v", bad, got)
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestFollowing(t *testing.T) {
	at := time.Date(2027, 3, 27, 12, 0, 0, 0, time.UTC) // a Saturday; clocks change on the next day in Berlin
	for _, c := range []struct {
		every, clock string
		day          int64
		zone, want   string
	}{
		{"day", "06:30", 1, "UTC", "2027-03-28T06:30:00Z"}, {"day", "06:30", 1, "Europe/Berlin", "2027-03-28T04:30:00Z"}, {"weekday", "08:00", 1, "UTC", "2027-03-29T08:00:00Z"},
		{"week", "13:00", 6, "UTC", "2027-03-27T13:00:00Z"}, {"week", "11:00", 6, "UTC", "2027-04-03T11:00:00Z"}, {"month", "05:00", 1, "UTC", "2027-04-01T05:00:00Z"},
	} {
		if got := time.Unix(following(c.every, c.clock, c.day, c.zone, at), 0).UTC().Format(time.RFC3339); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
	for _, clock := range []string{"", "25:00", "x"} {
		if following("day", clock, 1, "UTC", at) != 0 {
			t.Errorf("%q was accepted", clock)
		}
	}
}

func TestTemplateIsBare(t *testing.T) {
	sp := seedSpec()
	sp.Join = &Join{List: 3, Col: "c1", With: "Name"}
	sp.Filter = []Cond{{"c1", "contains", "secret"}, {"c2", "filled", ""}}
	sp.Stop = &Cond{"c1", "is", "secret"}
	if s := bare(sp).text(); strings.Contains(s, "secret") || strings.Contains(s, seeds) || strings.Contains(s, "join") || !strings.Contains(s, "filled") {
		t.Error(s)
	}
	if len(sp.Filter) != 2 || sp.Join == nil {
		t.Error("the route itself was changed")
	}
}
