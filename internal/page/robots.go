package page

import (
	"strconv"
	"strings"
	"time"
)

// Robots holds the rules of a robots.txt file for one program.
type Robots struct {
	allow, deny []string
	Delay       time.Duration
}

// ParseRobots reads the group for agent, or the group for everyone.
func ParseRobots(text, agent string) Robots {
	agent = token(agent)
	groups := map[string]*Robots{}
	cur, open := []string{}, false
	for i, l := range strings.Split(strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r", "\n"), "\n") {
		if i > 20000 {
			break
		}
		l, _, _ = strings.Cut(l, "#")
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		if k == "user-agent" {
			if !open {
				cur = nil
			}
			open = true
			n := token(v)
			cur = append(cur, n)
			if groups[n] == nil {
				groups[n] = &Robots{}
			}
			continue
		}
		if k != "allow" && k != "disallow" && k != "crawl-delay" {
			continue // a sitemap line does not end a group
		}
		open = false
		for _, n := range cur {
			g := groups[n]
			switch k {
			case "allow":
				if v != "" {
					g.allow = append(g.allow, plain(v))
				}
			case "disallow":
				if v != "" {
					g.deny = append(g.deny, plain(v))
				}
			case "crawl-delay":
				if s, err := strconv.ParseFloat(v, 64); err == nil && s > 0 {
					g.Delay = time.Duration(min(s, 86400) * float64(time.Second))
				}
			}
		}
	}
	if g := groups[agent]; g != nil {
		return *g
	}
	if g := groups["*"]; g != nil {
		return *g
	}
	return Robots{}
}

// token is the name of a program without its version.
func token(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.IndexFunc(s, func(r rune) bool { return r != '*' && r != '-' && r != '_' && (r < 'a' || r > 'z') }); i >= 0 {
		s = s[:i]
	}
	return s
}

// plain writes a path so that %7E and ~, or é and %C3%A9, are the same.
func plain(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' && i+2 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				c = byte(n)
				i += 2
				if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
					b.WriteByte(c)
				} else {
					b.WriteString("%" + strings.ToUpper(strconv.FormatUint(uint64(c)+256, 16)[1:]))
				}
				continue
			}
		}
		if c > 127 {
			b.WriteString("%" + strings.ToUpper(strconv.FormatUint(uint64(c), 16)))
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// Allowed reports whether a path with its query may be read. The longest rule wins, and allow wins a tie.
func (r Robots) Allowed(path string) bool {
	if path == "" {
		path = "/"
	}
	path = plain(path)
	longest := func(rs []string) int {
		n := -1
		for _, p := range rs {
			if len(p) > n && matches(p, path) {
				n = len(p)
			}
		}
		return n
	}
	return longest(r.allow) >= longest(r.deny)
}

func matches(rule, path string) bool {
	end := strings.HasSuffix(rule, "$")
	ps := strings.Split(strings.TrimSuffix(rule, "$"), "*")
	if !strings.HasPrefix(path, ps[0]) {
		return false
	}
	rest := path[len(ps[0]):]
	for i, p := range ps[1:] {
		if end && i == len(ps)-2 {
			return strings.HasSuffix(rest, p)
		}
		at := strings.Index(rest, p)
		if at < 0 {
			return false
		}
		rest = rest[at+len(p):]
	}
	return !end || rest == ""
}
