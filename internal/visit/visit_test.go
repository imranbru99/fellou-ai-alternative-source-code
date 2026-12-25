package visit

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/imranbru99/fellou-ai-alternative-source-code/internal/platform"
)

func setup(t *testing.T, r Rules, h http.Handler) (*Visitor, string) {
	t.Helper()
	db, err := platform.OpenDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	if r.Day == 0 {
		r.Day = 1000
	}
	v, err := New(db, func() Rules { return r }, []string{s.Listener.Addr().String()})
	if err != nil {
		t.Fatal(err)
	}
	return v, s.URL
}

func kind(err error) string {
	var p *Problem
	if errors.As(err, &p) {
		return p.Kind
	}
	return fmt.Sprint(err)
}

func TestPublic(t *testing.T) {
	for a, want := range map[string]bool{"8.8.8.8": true, "2606:4700::1111": true, "127.0.0.1": false, "10.1.2.3": false, "::1": false, "::ffff:127.0.0.1": false, "::ffff:8.8.8.8": true, "169.254.169.254": false, "100.64.1.1": false, "0.0.0.0": false, "fd00::1": false, "fe80::1": false, "64:ff9b::7f00:1": false, "2002:7f00:1::": false, "198.18.0.1": false, "255.255.255.255": false, "192.168.1.1": false} {
		if Public(netip.MustParseAddr(a)) != want {
			t.Errorf("%s should be %v", a, want)
		}
	}
}

func TestClean(t *testing.T) {
	v, _ := setup(t, Rules{}, http.NotFoundHandler())
	for in, want := range map[string]string{"example.com/a#b": "https://example.com/a", "HTTP://Example.com:80": "http://example.com/", "https://bücher.example/x?y": "https://xn--bcher-kva.example/x?y", "https://a.example.:443/": "https://a.example/"} {
		if u, err := v.Clean(in); err != nil || u.String() != want {
			t.Errorf("%s: %v %v", in, u, err)
		}
	}
	for _, in := range []string{"", "ftp://a.example", "file:///etc/passwd", "javascript:alert(1)", "http://u:p@a.example/", "http://127.0.0.1/", "http://[::1]/", "http://10.0.0.1:8080/", "http://a.example:22/", "http://0/", "http://2130706433/", "http://0x7f.1/", "http://127.1/", "http:///x", "/list", "http://169.254.169.254/latest"} {
		if u, err := v.Clean(in); err == nil {
			t.Errorf("%s was accepted as %s", in, u)
		}
	}
}

func TestRedirects(t *testing.T) {
	secret := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("a private address was asked") }))
	defer secret.Close()
	v, base := setup(t, Rules{}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/private":
			http.Redirect(w, r, secret.URL, 302)
		case "/name":
			http.Redirect(w, r, "http://localhost:8080/x", 302)
		case "/ring":
			http.Redirect(w, r, "/ring2", 302)
		case "/ring2":
			http.Redirect(w, r, "/ring", 302)
		case "/long":
			http.Redirect(w, r, "/long?"+r.URL.RawQuery+"x", 302)
		case "/scheme":
			w.Header().Set("Location", "file:///etc/passwd")
			w.WriteHeader(302)
		case "/ok":
			http.Redirect(w, r, "/end", 301)
		case "/hidden":
			http.Redirect(w, r, "/closed/x", 301)
		case "/robots.txt":
			fmt.Fprint(w, "User-agent: *\nDisallow: /closed")
		default:
			fmt.Fprint(w, "<p>end")
		}
	}))
	for p, want := range map[string]string{"/private": Address, "/name": Address, "/ring": Other, "/long": Other, "/scheme": Address, "/hidden": Refused, "/closed/y": Refused} {
		if _, err := v.Get(context.Background(), Ask{URL: base + p}); kind(err) != want {
			t.Errorf("%s: %v, want %s", p, err, want)
		}
	}
	if pg, err := v.Get(context.Background(), Ask{URL: base + "/ok"}); err != nil || pg.Final != base+"/end" {
		t.Error(pg, err)
	}
	if pg, err := v.Get(context.Background(), Ask{URL: base + "/closed/y", Own: true, OwnOf: "127.0.0.1"}); err != nil || !pg.Skipped {
		t.Error("own site", err)
	}
	if _, err := v.Get(context.Background(), Ask{URL: base + "/closed/y", Own: true, OwnOf: "other.example"}); kind(err) != Refused {
		t.Error("the confirmation is for one site only", err)
	}
}

// A name first points to a public address and at the time of the connection to a private one.
func TestChangingName(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	var n atomic.Int32
	go func() {
		b := make([]byte, 1500)
		for {
			k, from, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(b[:k]) != nil || len(m.Questions) == 0 {
				continue
			}
			m.Response, m.Additionals = true, nil
			if q := m.Questions[0]; q.Type == dnsmessage.TypeA {
				a := [4]byte{127, 0, 0, 1}
				if n.Add(1) == 1 {
					a = [4]byte{93, 184, 216, 34}
				}
				m.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET, TTL: 0}, Body: &dnsmessage.AResource{A: a}}}
			}
			out, _ := m.Pack()
			_, _ = pc.WriteTo(out, from)
		}
	}()
	names := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "udp", pc.LocalAddr().String())
	}}
	v, _ := setup(t, Rules{}, http.NotFoundHandler())
	if ips, err := names.LookupIPAddr(context.Background(), "turn.example."); err != nil || ips[0].String() != "93.184.216.34" {
		t.Fatal("the first answer is public", ips, err)
	}
	v.http.Transport = v.transport(names)
	_, err = v.Get(context.Background(), Ask{URL: "http://turn.example:8080/"})
	if kind(err) != Address || n.Load() < 2 {
		t.Fatalf("%v after %d questions", err, n.Load())
	}
}

func TestAnswers(t *testing.T) {
	var bomb bytes.Buffer
	z := gzip.NewWriter(&bomb)
	zero := make([]byte, 1<<20)
	for range 200 {
		_, _ = z.Write(zero)
	}
	_ = z.Close()
	v, base := setup(t, Rules{}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bomb":
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(bomb.Bytes())
		case "/br":
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Content-Encoding", "br")
			_, _ = w.Write([]byte("xx"))
		case "/pdf":
			w.Header().Set("Content-Type", "application/pdf")
		case "/later":
			w.Header().Set("Retry-After", "7200")
			w.WriteHeader(429)
		case "/403":
			w.WriteHeader(403)
		case "/500":
			w.WriteHeader(500)
			_, _ = w.Write([]byte("STACK TRACE"))
		case "/plain":
			_, _ = w.Write([]byte("<html><p>no type"))
		default:
			w.WriteHeader(404)
		}
	}))
	for _, c := range [][2]string{{"/bomb", Other}, {"/br", Other}, {"/pdf", Other}, {"/403", Refused}, {"/500", Trouble}, {"/none", Gone}, {"/plain", "<nil>"}, {"/later", Wait}, {"/plain", Wait}} {
		_, err := v.Get(context.Background(), Ask{URL: base + c[0]})
		if kind(err) != c[1] || err != nil && strings.Contains(err.Error(), "STACK") {
			t.Errorf("%s: %v, want %s", c[0], err, c[1])
		}
		var p *Problem
		if errors.As(err, &p) && p.Kind == Wait && time.Until(p.Until) < 100*time.Minute {
			t.Errorf("Retry-After is not kept: %s", p.Until)
		}
	}
}

func TestOneAtATime(t *testing.T) {
	var now, most, n atomic.Int32
	var mu sync.Mutex
	starts := []time.Time{}
	var last time.Time
	short := 0
	v, base := setup(t, Rules{Pause: 120 * time.Millisecond, Day: 9}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c := now.Add(1); c > most.Load() {
			most.Store(c)
		}
		mu.Lock()
		if !last.IsZero() && time.Since(last) < 115*time.Millisecond {
			short++
		}
		starts = append(starts, time.Now())
		mu.Unlock()
		n.Add(1)
		if !strings.HasPrefix(r.UserAgent(), "WayleaveBot/1.0 (self-hosted") {
			t.Error(r.UserAgent())
		}
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		last = time.Now()
		mu.Unlock()
		now.Add(-1)
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path != "/robots.txt" {
			fmt.Fprint(w, "<p>x")
		}
	}))
	var wg sync.WaitGroup
	var limited atomic.Int32
	for i := range 10 {
		wg.Go(func() {
			if _, err := v.Get(context.Background(), Ask{URL: fmt.Sprintf("%s/%d", base, i)}); kind(err) == Wait {
				limited.Add(1)
			} else if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if most.Load() != 1 || short > 0 {
		t.Errorf("%d at a time, %d pauses too short", most.Load(), short)
	}
	if n.Load() != 9 || limited.Load() == 0 {
		t.Errorf("%d requests, %d limited", n.Load(), limited.Load())
	}
}

func TestRobotsTrouble(t *testing.T) {
	var code atomic.Int32
	v, base := setup(t, Rules{}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/robots.txt" {
			if c := int(code.Load()); c == 301 {
				http.Redirect(w, r, "/elsewhere.txt", 301)
			} else {
				w.WriteHeader(c)
			}
			return
		}
		if r.URL.Path == "/elsewhere.txt" {
			fmt.Fprint(w, "User-agent: wayleavebot\nDisallow: /")
			return
		}
		fmt.Fprint(w, "<p>x")
	}))
	for _, c := range []struct {
		code int32
		want string
	}{{500, Wait}, {404, "<nil>"}, {403, "<nil>"}, {301, Refused}} {
		code.Store(c.code)
		v.Forget("127.0.0.1")
		if _, err := v.Get(context.Background(), Ask{URL: base + "/a"}); kind(err) != c.want {
			t.Errorf("robots.txt with %d: %v", c.code, err)
		}
	}
}

func TestStop(t *testing.T) {
	v, base := setup(t, Rules{}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			w.Header().Set("Content-Type", "text/html")
			for range 40 {
				fmt.Fprint(w, "x")
				w.(http.Flusher).Flush()
				time.Sleep(50 * time.Millisecond)
			}
		}
	}))
	ctx, stop := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer stop()
	st := time.Now()
	if _, err := v.Get(ctx, Ask{URL: base + "/slow"}); err == nil || time.Since(st) > time.Second {
		t.Error(err, time.Since(st))
	}
}
