package page

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Formats of numbers. Auto decides by the look of the number and then by the language of the page.
const (
	Auto  = "auto"
	Comma = "comma" // 1.234,56
	Point = "point" // 1,234.56
)

func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if r > 127 && unicode.Is(unicode.Nd, r) { // Arabic, Persian, Hindi, Bengali and other digits stand in blocks of ten
			z := r
			for unicode.Is(unicode.Nd, z-1) && r-z < 9 {
				z--
			}
			if d := r - z; d >= 0 && d <= 9 {
				return '0' + d
			}
		}
		switch r {
		case '٫':
			return ','
		case '٬', '’', '\u02bc':
			return '\''
		case '−', '–', '—', '‒':
			return '-'
		case '\u00a0', '\u202f', '\u2009', '\u2007':
			return ' '
		}
		return r
	}, s)
}

var numberRe = regexp.MustCompile(`\d(?:[\d.,']| (?:\d{3})(?:\D|$))*`)

func commaLang(lang string) bool {
	l, region, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(lang, "_", "-")), "-")
	switch l {
	case "de", "fr", "it":
		return region != "ch" && region != "li"
	case "es":
		return region != "mx" && region != "us" && region != "pr"
	case "nl", "pt", "da", "nb", "nn", "no", "sv", "fi", "pl", "cs", "sk", "sl", "hr", "sr", "hu", "ro", "bg", "ru", "uk", "be", "tr", "el", "id", "vi", "lt", "lv", "et", "is", "ca", "gl", "eu", "az", "ka", "kk":
		return true
	}
	return false
}

// Number reads the first number of a text. The result is written like 1234.5. sure is false when the text
// can be read in two ways, such as 1.234.
func Number(s, format, lang string) (value string, sure, ok bool) {
	s = digits(s)
	// spaces between groups of three digits
	for {
		t := groupRe.ReplaceAllString(s, "$1$2")
		if t == s {
			break
		}
		s = t
	}
	at := numberRe.FindStringIndex(s)
	if at == nil {
		return "", false, false
	}
	n := strings.TrimRight(strings.TrimSpace(s[at[0]:at[1]]), ".,' ")
	n = strings.ReplaceAll(strings.ReplaceAll(n, "'", ""), " ", "")
	if len(n) > 40 {
		return "", false, false
	}
	front := strings.TrimRight(s[:at[0]], " ")
	minus := false
	for _, sym := range []string{"€", "$", "£", "¥", "₹", "৳", "EUR", "USD", "GBP", "CHF"} {
		front = strings.TrimRight(strings.TrimSuffix(front, sym), " ")
	}
	if strings.HasSuffix(front, "-") {
		r := []rune(strings.TrimSuffix(front, "-"))
		minus = len(r) == 0 || !unicode.IsLetter(r[len(r)-1]) && !unicode.IsDigit(r[len(r)-1]) && !(r[len(r)-1] == ' ' && len(r) > 1 && (unicode.IsLetter(r[len(r)-2]) || unicode.IsDigit(r[len(r)-2])))
	}
	sure = true
	c, p := strings.LastIndex(n, ","), strings.LastIndex(n, ".")
	dec := byte(0)
	switch {
	case c >= 0 && p >= 0:
		dec = ','
		if p > c {
			dec = '.'
		}
	case c < 0 && p < 0:
	default:
		sep, last := byte(','), c
		if p >= 0 {
			sep, last = '.', p
		}
		if strings.Count(n, string(sep)) > 1 {
			if !groups(n, sep) {
				return "", false, false // 1.2.3 is a version or a date, not a number
			}
			break
		}
		behind := len(n) - last - 1
		if behind != 3 || last > 3 || n[0] == '0' {
			dec = sep
			break
		}
		switch format {
		case Comma:
			if sep == ',' {
				dec = ','
			}
		case Point:
			if sep == '.' {
				dec = '.'
			}
		default:
			if commaLang(lang) == (sep == ',') {
				dec = sep
			}
			sure = false
		}
	}
	whole, frac := n, ""
	if dec != 0 {
		i := strings.LastIndexByte(n, dec)
		whole, frac = n[:i], n[i+1:]
		other := byte('.')
		if dec == '.' {
			other = ','
		}
		if strings.IndexByte(whole, dec) >= 0 || strings.IndexByte(whole, other) >= 0 && !groups(whole, other) {
			return "", false, false
		}
	}
	whole = strings.NewReplacer(".", "", ",", "").Replace(whole)
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	if frac = strings.TrimRight(frac, "0"); frac != "" {
		whole += "." + frac
	}
	if minus && whole != "0" {
		whole = "-" + whole
	}
	return whole, sure, true
}

var groupRe = regexp.MustCompile(`(\d) (\d{3})\b`)

func groups(n string, sep byte) bool {
	gs := strings.Split(n, string(sep))
	if len(gs[0]) > 3 || gs[0] == "" {
		return false
	}
	last := len(gs) - 1
	for i, g := range gs[1:] {
		if len(g) != 3 && (len(g) != 2 || i+1 == last) { // 12,34,567 is written like that in India
			return false
		}
	}
	return true
}

// Less compares two numbers written by Number.
func Less(a, b string) (less, ok bool) {
	x, ok1 := new(big.Rat).SetString(a)
	y, ok2 := new(big.Rat).SetString(b)
	if len(a) > 60 || len(b) > 60 || !ok1 || !ok2 {
		return false, false
	}
	return x.Cmp(y) < 0, true
}

var months = func() map[string]int {
	m := map[string]int{}
	for _, l := range []string{
		"january february march april may june july august september october november december",
		"jan feb mar apr may jun jul aug sep oct nov dec", "- - - - - - - - sept - - -",
		"januar februar märz april mai juni juli august september oktober november dezember", "jan feb mär apr mai jun jul aug sep okt nov dez", "jänner feber mrz - - - - - - - - -",
		"janvier février mars avril mai juin juillet août septembre octobre novembre décembre", "janv févr mars avr mai juin juil août sept oct nov déc", "- fevrier - - - - - aout - - - decembre",
		"enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre", "ene feb mar abr may jun jul ago sep oct nov dic",
		"gennaio febbraio marzo aprile maggio giugno luglio agosto settembre ottobre novembre dicembre", "gen feb mar apr mag giu lug ago set ott nov dic",
		"janeiro fevereiro março abril maio junho julho agosto setembro outubro novembro dezembro", "jan fev mar abr mai jun jul ago set out nov dez",
		"januari februari maart april mei juni juli augustus september oktober november december", "jan feb mrt apr mei jun jul aug sep okt nov dec",
		"januari februari mars april maj juni juli augusti september oktober november december", "januar februar marts april maj juni juli august september oktober november december",
		"stycznia lutego marca kwietnia maja czerwca lipca sierpnia września października listopada grudnia",
		"января февраля марта апреля мая июня июля августа сентября октября ноября декабря",
		"ocak şubat mart nisan mayıs haziran temmuz ağustos eylül ekim kasım aralık",
		"- subat - - mayis - - agustos eylul - kasim aralik",
		"জানুয়ারি ফেব্রুয়ারি মার্চ এপ্রিল মে জুন জুলাই আগস্ট সেপ্টেম্বর অক্টোবর নভেম্বর ডিসেম্বর",
	} {
		for i, w := range strings.Fields(l) {
			if w != "-" {
				m[w] = i + 1
			}
		}
	}
	return m
}()

var (
	isoRe   = regexp.MustCompile(`(?:^|\D)(\d{4})-(\d{1,2})-(\d{1,2})(?:[T ](\d{2}):(\d{2}))?`)
	bigRe   = regexp.MustCompile(`(?:^|\D)(\d{4})[./年] ?(\d{1,2})[./月] ?(\d{1,2})(?:\D|$)`)
	smallRe = regexp.MustCompile(`(?:^|\D)(\d{1,2})([./-]) ?(\d{1,2})[./-] ?(\d{4}|\d{2})(?:\D|$)`)
	clockRe = regexp.MustCompile(`(?:^|\D)([01]?\d|2[0-3]):([0-5]\d)(?: ?([AaPp])\.?[Mm])?`)
	yearRe  = regexp.MustCompile(`(?:^|\D)((?:19|20|21)\d{2})(?:\D|$)`)
	dayRe   = regexp.MustCompile(`(?:^|\D)(\d{1,2})(?:st|nd|rd|th|er|º|°|\.)?(?:\D|$)`)
)

func day(y, m, d int) (string, bool) {
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if y < 1000 || y > 9999 || m < 1 || m > 12 || t.Day() != d || int(t.Month()) != m {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

// Date reads a date. order is "dmy", "mdy" or empty for the custom of the language. The result is written
// like 2026-03-12 or 2026-03-12 19:30. sure is false for dates such as 03/04/2026 on an English page.
func Date(s, order, lang string) (value string, sure, ok bool) {
	s = digits(s)
	num := func(s string) int { n, _ := strconv.Atoi(s); return n }
	clock := func(v string) string {
		if m := clockRe.FindStringSubmatch(s); m != nil {
			h := num(m[1])
			if m[3] != "" && h >= 1 && h <= 12 {
				h %= 12
				if strings.EqualFold(m[3], "p") {
					h += 12
				}
			}
			return v + " " + time.Date(2000, 1, 1, h, num(m[2]), 0, 0, time.UTC).Format("15:04")
		}
		return v
	}
	if m := isoRe.FindStringSubmatch(s); m != nil {
		if v, good := day(num(m[1]), num(m[2]), num(m[3])); good {
			if m[4] != "" {
				return v + " " + m[4] + ":" + m[5], true, true
			}
			return clock(v), true, true
		}
		return "", false, false
	}
	if m := bigRe.FindStringSubmatch(s); m != nil {
		if v, good := day(num(m[1]), num(m[2]), num(m[3])); good {
			return clock(v), true, true
		}
		return "", false, false
	}
	if m := smallRe.FindStringSubmatch(s); m != nil {
		a, b, y := num(m[1]), num(m[3]), num(m[4])
		if y < 100 {
			y += 2000
			if y > time.Now().Year()+20 {
				y -= 100
			}
		}
		sure := true
		if order == "" {
			l := strings.ToLower(lang)
			switch {
			case a > 12:
				order = "dmy"
			case b > 12:
				order = "mdy"
			case m[2] == "." || l != "" && !strings.HasPrefix(l, "en") || l == "en-gb" || l == "en-au" || l == "en-ie" || l == "en-nz" || l == "en-in":
				order = "dmy"
			case l == "en-us":
				order = "mdy"
			default:
				order, sure = "dmy", a == b
			}
		}
		if order == "mdy" {
			a, b = b, a
		}
		if v, good := day(y, b, a); good {
			return clock(v), sure, true
		}
		return "", false, false
	}
	// a month written as a word
	month := 0
	rest := s
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsMark(r) }) {
		if n := months[strings.ToLower(w)]; n > 0 {
			month = n
			rest = strings.Replace(s, w, " | ", 1)
			break
		}
	}
	y := yearRe.FindStringSubmatchIndex(rest)
	if month == 0 || y == nil {
		return "", false, false
	}
	year := num(rest[y[2]:y[3]])
	rest = clockRe.ReplaceAllString(rest[:y[2]]+" "+rest[y[3]:], " ")
	// the day stands next to the month
	left, right, _ := strings.Cut(rest, "|")
	d := 0
	if ms := dayRe.FindAllStringSubmatch(left, -1); len(ms) > 0 {
		d = num(ms[len(ms)-1][1])
	} else if m := dayRe.FindStringSubmatch(right); m != nil {
		d = num(m[1])
	}
	if v, good := day(year, month, d); good {
		return clock(v), true, true
	}
	return "", false, false
}

var (
	mailRe  = regexp.MustCompile(`[\p{L}\p{N}._%+-]+(?:@| ?\[at\] ?| ?\(at\) ?)[\p{L}\p{N}-]+\.[\p{L}\p{N}.-]*\p{L}`)
	phoneRe = regexp.MustCompile(`(?:\+|\b00)[1-9]\d{0,2}[\d ()./-]{6,18}\d`)
	telRe   = regexp.MustCompile(`(?i)\b(tel|phone|telefon|téléphone|teléfono|mobile|mobil|handy|fax|call)\b\W{0,4}\+?[\d(][\d ()./-]{5,18}\d`)
	bornRe  = regexp.MustCompile(`(?i)(e-?mail|phone|telefon|téléphone|teléfono|mobile number|date of birth|birthday|geburtstag|home address|passport)`)
)

// Personal says why a value looks like data about a person, or gives an empty text.
func Personal(name, value string) string {
	v := digits(value)
	switch {
	case mailRe.MatchString(v):
		return "e-mail address"
	case phoneRe.MatchString(v) || telRe.MatchString(v):
		return "phone number"
	case bornRe.MatchString(name) && value != "":
		return "contact or birth details"
	}
	return ""
}

// Kind guesses what a set of values is.
func Kind(values []string, lang string) string {
	n, d, all := 0, 0, 0
	for _, v := range values {
		if v == "" {
			continue
		}
		all++
		if _, _, ok := Date(v, "", lang); ok && len([]rune(v)) < 45 {
			d++
			continue
		}
		if _, _, ok := Number(v, Auto, lang); ok && mostlyNumber(v) {
			n++
		}
	}
	switch {
	case all == 0:
		return "text"
	case d*10 >= all*8:
		return "date"
	case n*10 >= all*8:
		return "number"
	}
	return "text"
}

func mostlyNumber(s string) bool {
	d, l := 0, 0
	for _, r := range s {
		if unicode.IsDigit(r) {
			d++
		} else if unicode.IsLetter(r) {
			l++
		}
	}
	return d > 0 && l <= 4 && l <= d*2 && len([]rune(s)) < 24 && (len(numberRe.FindAllString(digits(s), 3)) == 1)
}

// Tidy leaves out a text in front of and behind a value.
func Tidy(s, after, before string) string {
	if after != "" {
		if i := indexFold(s, after); i >= 0 {
			s = string([]rune(s)[i+len([]rune(after)):])
		}
	}
	if before != "" {
		if i := indexFold(s, before); i >= 0 {
			s = string([]rune(s)[:i])
		}
	}
	return strings.TrimSpace(s)
}

// indexFold gives the position in letters. Letters can change their length in bytes when their case changes.
func indexFold(s, want string) int {
	a, b := []rune(s), []rune(want)
	for i := 0; i+len(b) <= len(a); i++ {
		if strings.EqualFold(string(a[i:i+len(b)]), want) {
			return i
		}
	}
	return -1
}

// Fold prepares a text for comparing: one space between words, no difference between capital and small letters.
func Fold(s string) string {
	return strings.Map(func(r rune) rune { return unicode.ToLower(unicode.ToUpper(r)) }, squeeze(s, 500))
}
