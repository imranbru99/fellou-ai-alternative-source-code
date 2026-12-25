// Package visit asks other people's websites for pages, politely: one request at a time for each site,
// with a pause in between, following robots.txt, and never to private addresses.
package visit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/idna"

	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/page"
	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/platform"
)

const (
	// Name is what sites write into robots.txt to address this program.
	Name    = "WayleaveBot"
	MaxBody = 3 << 20
	slowest = 25 * time.Second
	patient = 25 * time.Second // a longer wait is given back to the caller
)

// Kinds of problems.
const (
	Refused = "refused" // robots.txt or the operator says no
	Address = "address" // the address cannot be visited
	Gone    = "gone"    // the site says that there is no such page
	Wait    = "wait"    // come back at Until
	Trouble = "trouble" // the site had a problem, another try may work
	Other   = "other"   // the answer is not a web page
)

// Problem explains in plain words why there is no page.
type Problem struct {
	Kind, Text string
	Until      time.Time
	Status     int
}

func (p *Problem) Error() string { return p.Text }

func problem(kind, format string, a ...any) *Problem {
	return &Problem{Kind: kind, Text: fmt.Sprintf(format, a...)}
}

// Ask is one wish for a page.
type Ask struct {
	URL   string
	Own   bool          // the owner of the workspace confirmed that this site is their own: robots.txt is not applied
	OwnOf string        // the host the confirmation is for
	Pause time.Duration // a longer pause than usual
	Day   int64         // a lower daily limit than usual, 0 for none
}

// Page is the answer of a site.
type Page struct {
	Body        []byte
	Type, Final string
	Status      int
	At          time.Time
	Skipped     bool // robots.txt was not applied
}

// Rules are the settings of the operator.
type Rules struct {
	Contact string
	Pause   time.Duration
	Day     int64
	Blocked []string
}

// Visitor is shared by all workspaces, so that a site meets one careful visitor and not many.
type Visitor struct {
	db       *platform.DB
	rules    func() Rules
	http     *http.Client
	Practice map[string]http.Handler // sites that live inside this program
	private  map[string]bool
	mu       sync.Mutex
	lanes    map[string]chan struct{}
	robots   map[string]known
}

type known struct {
	r    page.Robots
	fail string
	at   time.Time
}

const schema = `
CREATE TABLE IF NOT EXISTS hosts(host TEXT PRIMARY KEY, next_at INTEGER NOT NULL DEFAULT 0, wait_until INTEGER NOT NULL DEFAULT 0, day TEXT NOT NULL DEFAULT '', n INTEGER NOT NULL DEFAULT 0, total INTEGER NOT NULL DEFAULT 0, last_status INTEGER NOT NULL DEFAULT 0, last_at INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS robots_seen(origin TEXT PRIMARY KEY, status INTEGER NOT NULL, body TEXT NOT NULL, at INTEGER NOT NULL);
`

// New builds the visitor. private lists host:port pairs in the operator's own network that routes may use.
func New(db *platform.DB, rules func() Rules, private []string) (*Visitor, error) {
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	v := &Visitor{db: db, rules: rules, private: map[string]bool{}, lanes: map[string]chan struct{}{}, robots: map[string]known{}, Practice: map[string]http.Handler{}}
	for _, p := range private {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			v.private[p] = true
		}
	}
	v.http = &http.Client{Transport: v.transport(nil), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return v, nil
}

var errPrivate = errors.New("private address")

func (v *Visitor) transport(names *net.Resolver) *http.Transport {
	open := &net.Dialer{Timeout: 10 * time.Second, Resolver: names}
	safe := &net.Dialer{Timeout: 10 * time.Second, Resolver: names, Control: func(_, addr string, _ syscall.RawConn) error {
		// this looks at the address that is really used, so a name that changes its mind after a check gains nothing
		ap, err := netip.ParseAddrPort(addr)
		if err != nil || !Public(ap.Addr()) {
			return errPrivate
		}
		return nil
	}}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if v.private[strings.ToLower(addr)] {
				return open.DialContext(ctx, network, addr)
			}
			return safe.DialContext(ctx, network, addr)
		},
		TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 20 * time.Second, MaxResponseHeaderBytes: 256 << 10, IdleConnTimeout: 30 * time.Second, MaxIdleConnsPerHost: 1, ForceAttemptHTTP2: true,
	}
}

var closedNets = func() []netip.Prefix {
	out := []netip.Prefix{}
	for _, s := range []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/3", "2001::/32", "2001:db8::/32", "2002::/16", "3fff::/20"} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// Public reports whether an address belongs to the open internet.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || a.Zone() != "" || a.Is6() && !netip.MustParsePrefix("2000::/3").Contains(a) {
		return false
	}
	for _, n := range closedNets {
		if n.Contains(a) {
			return false
		}
	}
	return true
}

// Clean checks an address that a person or a page gave, and writes it in one form.
func (v *Visitor) Clean(s string) (*url.URL, error) {
	s = strings.TrimSpace(s)
	if s != "" && !strings.Contains(s, "://") && strings.Contains(s, ".") && !strings.HasPrefix(s, "/") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || len(s) > 2000 || u.Hostname() == "" || u.Opaque != "" {
		return nil, problem(Address, "This is not a full web address. It should look like https://example.com/list.")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, problem(Address, "Only addresses with http:// or https:// can be visited.")
	}
	if u.User != nil {
		return nil, problem(Address, "Leave names and passwords out of the address. Wayleave does not sign in anywhere.")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if a, err := netip.ParseAddr(host); err != nil {
		if host, err = idna.Lookup.ToASCII(host); err != nil || host == "" || numeric(host[strings.LastIndexByte(host, '.')+1:]) {
			return nil, problem(Address, "The name of the site is not valid.")
		}
	} else if !Public(a) && !v.private[net.JoinHostPort(host, port(u))] {
		return nil, problem(Address, "Private and local addresses are not visited.")
	}
	p := u.Port()
	if p == "80" && u.Scheme == "http" || p == "443" && u.Scheme == "https" {
		p = ""
	}
	if p != "" && p != "80" && p != "443" && p != "8080" && p != "8443" && !v.private[net.JoinHostPort(host, p)] {
		return nil, problem(Address, "Only the usual web ports can be visited.")
	}
	if u.Host = host; strings.Contains(host, ":") {
		u.Host = "[" + host + "]"
	}
	if p != "" {
		u.Host += ":" + p
	}
	if u.Path == "" {
		u.Path = "/"
	}
	u.Fragment, u.RawFragment = "", ""
	return u, nil
}

// numeric finds names such as 0x7f.1 or 2130706433, which some systems read as an address.
func numeric(label string) bool {
	return label != "" && label[0] >= '0' && label[0] <= '9' && (strings.HasPrefix(label, "0x") || strings.Trim(label, "0123456789") == "")
}

func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "http" {
		return "80"
	}
	return "443"
}

// Site is the name under which requests are counted: www and other ports belong to the same site.
func Site(u *url.URL) string { return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") }

// UserAgent is the honest name in every request.
func (v *Visitor) UserAgent() string {
	c := strings.Map(func(r rune) rune {
		if r < 32 || r > 126 || strings.ContainsRune(`()\`, r) {
			return -1
		}
		return r
	}, v.rules().Contact)
	if c = strings.TrimSpace(c); c == "" {
		return Name + "/1.0 (self-hosted page reader; follows robots.txt)"
	}
	return Name + "/1.0 (self-hosted page reader; follows robots.txt; contact: " + c + ")"
}

func (v *Visitor) lane(site string) chan struct{} {
	v.mu.Lock()
	defer v.mu.Unlock()
	l := v.lanes[site]
	if l == nil {
		l = make(chan struct{}, 1)
		v.lanes[site] = l
	}
	return l
}

type still struct{}

// Still makes practice sites answer without a pause. It has no effect on real sites.
func Still(ctx context.Context) context.Context { return context.WithValue(ctx, still{}, true) }

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// send makes one request when it is this caller's turn. The turn ends after the whole answer was read.
func (v *Visitor) send(ctx context.Context, u *url.URL, ask Ask, limit int64) (rs *http.Response, body []byte, err error) {
	r, site, practice := v.rules(), Site(u), v.Practice[u.Hostname()]
	for _, b := range r.Blocked {
		if site == b || strings.HasSuffix(site, "."+b) {
			return nil, nil, problem(Refused, "The operator of this server does not allow visits to %s.", site)
		}
	}
	pause := max(r.Pause, ask.Pause)
	v.mu.Lock()
	if k, ok := v.robots[u.Scheme+"://"+u.Host]; ok {
		pause = max(pause, min(k.r.Delay, time.Hour))
	}
	v.mu.Unlock()
	if practice != nil {
		if pause = 200 * time.Millisecond; ctx.Value(still{}) != nil {
			pause = 0
		}
	}
	lane := v.lane(site)
	select {
	case lane <- struct{}{}:
	case <-ctx.Done():
		return nil, nil, problem(Wait, "Other routes are using %s right now.", site)
	}
	defer func() { <-lane }()
	now := time.Now()
	h, err := v.db.One("SELECT * FROM hosts WHERE host=?", site)
	if err != nil {
		return nil, nil, err
	}
	if h == nil {
		h = platform.Row{}
	}
	if until := time.UnixMilli(h.I("wait_until")); until.Sub(now) > patient {
		p := problem(Wait, "%s asked for a longer pause.", site)
		p.Until = until
		return nil, nil, p
	} else if d := time.UnixMilli(max(h.I("next_at"), h.I("wait_until"))).Sub(now); d > 0 {
		if practice != nil {
			d = min(d, pause)
		}
		if d > patient {
			p := problem(Wait, "%s asks for a long pause between two visits.", site)
			p.Until = now.Add(d)
			return nil, nil, p
		}
		if sleep(ctx, d) != nil {
			return nil, nil, problem(Wait, "Other routes are using %s right now.", site)
		}
	}
	now = time.Now()
	day, most := now.UTC().Format("2006-01-02"), r.Day
	if ask.Day > 0 {
		most = min(most, ask.Day)
	}
	if practice != nil {
		most = 100000
	}
	if h.S("day") == day && h.I("n") >= most {
		p := problem(Wait, "The daily limit of %d requests to %s is reached.", most, site)
		p.Until = now.UTC().Truncate(24 * time.Hour).Add(24*time.Hour + time.Minute)
		return nil, nil, p
	}
	if _, err := v.db.Run("INSERT INTO hosts(host,next_at,day,n,total,last_at) VALUES(?1,?2,?3,1,1,?4) ON CONFLICT(host) DO UPDATE SET next_at=?2, n=CASE WHEN day=?3 THEN n+1 ELSE 1 END, day=?3, total=total+1, last_at=?4", site, now.Add(pause).UnixMilli(), day, now.Unix()); err != nil {
		return nil, nil, err
	}
	c, stop := context.WithTimeout(ctx, slowest)
	defer stop()
	rq, err := http.NewRequestWithContext(c, "GET", u.String(), nil)
	if err != nil {
		return nil, nil, problem(Address, "The address is not valid.")
	}
	rq.Header.Set("User-Agent", v.UserAgent())
	rq.Header.Set("Accept", "text/html, application/xhtml+xml;q=0.9, text/plain;q=0.5")
	if practice != nil {
		w := &shelf{h: http.Header{}, code: 200}
		practice.ServeHTTP(w, rq)
		rs, body = &http.Response{StatusCode: w.code, Header: w.h, Request: rq}, w.b
	} else {
		if rs, err = v.http.Do(rq); err != nil {
			err = plainly(ctx, err)
		} else {
			defer rs.Body.Close()
			if rs.StatusCode/100 != 3 {
				if body, err = io.ReadAll(io.LimitReader(rs.Body, limit+1)); err != nil {
					err = plainly(ctx, err)
				}
			}
			if ce := rs.Header.Get("Content-Encoding"); err == nil && ce != "" && ce != "identity" {
				err = problem(Other, "The answer is packed in a way that was not asked for.")
			}
		}
	}
	end, status, until := time.Now(), 0, time.Time{}
	if rs != nil {
		status = rs.StatusCode
		if status == 429 || status == 503 {
			until = end.Add(retryAfter(rs.Header.Get("Retry-After"), status, end))
		}
	}
	_, _ = v.db.Run("UPDATE hosts SET next_at=?, last_status=?, wait_until=MAX(wait_until,?) WHERE host=?", end.Add(pause).UnixMilli(), status, max(0, until.UnixMilli()), site)
	return rs, body, err
}

func retryAfter(h string, status int, now time.Time) time.Duration {
	d := 30 * time.Minute
	if status == 503 {
		d = 5 * time.Minute
	}
	if n, err := strconv.ParseInt(strings.TrimSpace(h), 10, 64); err == nil && n >= 0 {
		d = time.Duration(min(n, 30*86400)) * time.Second
	} else if t, err := http.ParseTime(h); err == nil {
		d = min(t.Sub(now), 30*24*time.Hour)
	}
	return max(d, 0)
}

type shelf struct {
	h    http.Header
	code int
	b    []byte
}

func (s *shelf) Header() http.Header { return s.h }
func (s *shelf) WriteHeader(c int)   { s.code = c }
func (s *shelf) Write(p []byte) (int, error) {
	s.b = append(s.b, p...)
	return len(p), nil
}

// plainly hides the technical details of a failed request.
func plainly(ctx context.Context, err error) error {
	var ne net.Error
	var dns *net.DNSError
	m := err.Error()
	switch {
	case errors.Is(err, errPrivate):
		return problem(Address, "Private and local addresses are not visited.")
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &dns) && dns.IsNotFound:
		return problem(Address, "There is no site with this name.")
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout():
		return problem(Trouble, "The site did not answer in time.")
	case strings.Contains(m, "certificate") || strings.Contains(m, "x509"):
		return problem(Address, "The certificate of the site is not valid.")
	case strings.Contains(m, "gzip"):
		return problem(Trouble, "The answer of the site was damaged.")
	}
	return problem(Trouble, "The site could not be reached.")
}

// Get fetches one page. Each step of a redirect is checked and counted like a first request.
func (v *Visitor) Get(ctx context.Context, ask Ask) (*Page, error) {
	u, err := v.Clean(ask.URL)
	if err != nil {
		return nil, err
	}
	pg := &Page{}
	seen := map[string]bool{}
	for range 6 {
		if seen[u.String()] {
			return nil, problem(Other, "The site forwards in circles.")
		}
		seen[u.String()] = true
		if ask.Own && Site(u) == ask.OwnOf {
			pg.Skipped = true
		} else if err := v.allowed(ctx, u, ask); err != nil {
			return nil, err
		}
		rs, body, err := v.send(ctx, u, ask, MaxBody)
		if err != nil {
			return nil, err
		}
		if s := rs.StatusCode; s >= 300 && s < 400 && s != 304 {
			to, err := u.Parse(rs.Header.Get("Location"))
			if err != nil || rs.Header.Get("Location") == "" {
				return nil, problem(Other, "The site forwards to an address that does not work.")
			}
			if to, err = v.Clean(to.String()); err != nil {
				var p *Problem
				errors.As(err, &p)
				return nil, problem(Address, "The site forwards to an address that is not visited. %s", p.Text)
			}
			u = to
			continue
		}
		if err := answer(rs, Site(u)); err != nil {
			return nil, err
		}
		if len(body) > MaxBody {
			return nil, problem(Other, "The page is larger than %d MB.", MaxBody>>20)
		}
		pg.Type = rs.Header.Get("Content-Type")
		kind, _, _ := strings.Cut(strings.ToLower(pg.Type), ";")
		if kind = strings.TrimSpace(kind); kind == "" {
			kind, _, _ = strings.Cut(http.DetectContentType(body), ";")
		}
		if kind != "text/html" && kind != "application/xhtml+xml" {
			return nil, problem(Other, "This is not a web page but a file of the type %s.", platform.Trunc(60, kind))
		}
		pg.Body, pg.Final, pg.Status, pg.At = body, u.String(), rs.StatusCode, time.Now()
		return pg, nil
	}
	return nil, problem(Other, "The site forwards more than five times.")
}

func answer(rs *http.Response, site string) error {
	s := rs.StatusCode
	if s >= 200 && s < 300 {
		return nil
	}
	p := problem(Trouble, "The site answered with error %d.", s)
	switch {
	case s == 401 || s == 403 || s == 407 || s == 451:
		p = problem(Refused, "The site does not let this program in (error %d). Wayleave accepts that and does not try to look like somebody else.", s)
	case s == 404 || s == 410:
		p = problem(Gone, "There is no page at this address (error %d).", s)
	case s == 429 || s == 503:
		p = problem(Wait, "%s asked for a break (error %d).", site, s)
		p.Until = time.Now().Add(retryAfter(rs.Header.Get("Retry-After"), s, time.Now()))
	case s < 500:
		p = problem(Other, "The site answered with error %d.", s)
	}
	p.Status = s
	return p
}

// allowed asks robots.txt. The answer is kept for twelve hours, a failure for ten minutes.
func (v *Visitor) allowed(ctx context.Context, u *url.URL, ask Ask) error {
	origin := u.Scheme + "://" + u.Host
	v.mu.Lock()
	k, ok := v.robots[origin]
	v.mu.Unlock()
	if !ok || k.fail == "" && time.Since(k.at) > 12*time.Hour || k.fail != "" && time.Since(k.at) > 10*time.Minute {
		var err error
		if k, err = v.ask(ctx, u, ask); err != nil {
			return err
		}
		v.mu.Lock()
		if len(v.robots) > 5000 {
			v.robots = map[string]known{}
		}
		v.robots[origin] = k
		v.mu.Unlock()
	}
	if k.fail != "" {
		p := problem(Wait, "%s could not say what programs may read (robots.txt: %s). That counts as no for now.", Site(u), k.fail)
		p.Until = k.at.Add(11 * time.Minute)
		return p
	}
	if !k.r.Allowed(u.RequestURI()) {
		return problem(Refused, "%s does not want programs on this page (robots.txt).", Site(u))
	}
	return nil
}

func (v *Visitor) ask(ctx context.Context, u *url.URL, ask Ask) (known, error) {
	k := known{at: time.Now()}
	origin := u.Scheme + "://" + u.Host
	keep := func(status int, body string) {
		_, _ = v.db.Run("INSERT INTO robots_seen(origin,status,body,at) VALUES(?1,?2,?3,?4) ON CONFLICT(origin) DO UPDATE SET status=?2,body=?3,at=?4", origin, status, platform.Trunc(20000, page.Decode([]byte(body), "text/plain; charset=utf-8")), k.at.Unix())
	}
	at := &url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/robots.txt"}
	for range 6 {
		rs, body, err := v.send(ctx, at, ask, 500<<10)
		if err != nil {
			var p *Problem
			if errors.As(err, &p) && (p.Kind == Trouble || p.Kind == Other) {
				k.fail = "no answer"
				keep(0, "")
				return k, nil
			}
			return k, err // a wait, a private address or a stop of the server says nothing about the rules
		}
		s := rs.StatusCode
		switch {
		case s >= 300 && s < 400 && s != 304:
			to, err := at.Parse(rs.Header.Get("Location"))
			if err == nil && rs.Header.Get("Location") != "" {
				to, err = v.Clean(to.String())
			}
			if err != nil || rs.Header.Get("Location") == "" {
				keep(s, "")
				return k, nil // no rules can be found there
			}
			at = to
			continue
		case s == 429 || s >= 500:
			k.fail = "error " + strconv.Itoa(s)
			keep(s, "")
		case s >= 200 && s < 300:
			k.r = page.ParseRobots(string(body), Name)
			keep(s, string(body))
		default:
			keep(s, "")
		}
		return k, nil
	}
	keep(310, "")
	return k, nil
}

// Forget drops what is known about the rules of a site.
func (v *Visitor) Forget(site string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for o := range v.robots {
		if u, err := url.Parse(o); err == nil && Site(u) == site {
			delete(v.robots, o)
		}
	}
}
