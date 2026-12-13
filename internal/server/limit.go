package server

import (
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	loginFailures = 5  // per login and IP
	ipFailures    = 30 // per IP, any login
	failWindow    = 15 * time.Minute

	mcpRate  = 10  // requests a second per key
	mcpBurst = 100 // requests in a row before the rate applies

	maxTracked = 10000
)

// failures counts failed attempts per key; after max of them within window
// the key is locked for window.
type failures struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	now    func() time.Time
	keys   map[string]*failCount
}

type failCount struct {
	n     int
	start time.Time
	until time.Time
}

func newFailures(max int, window time.Duration) *failures {
	return &failures{max: max, window: window, now: time.Now, keys: map[string]*failCount{}}
}

// locked returns how long the key stays locked, or 0.
func (f *failures) locked(key string) time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c := f.keys[key]; c != nil {
		if d := c.until.Sub(f.now()); d > 0 {
			return d
		}
	}
	return 0
}

// fail counts a failure and reports whether it locked the key.
func (f *failures) fail(key string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	c := f.keys[key]
	if c == nil || (now.Sub(c.start) > f.window && now.After(c.until)) {
		if len(f.keys) >= maxTracked {
			f.purge(now)
		}
		c = &failCount{start: now}
		f.keys[key] = c
	}
	c.n++
	if c.n >= f.max {
		locked := c.until.Before(now)
		c.until = now.Add(f.window)
		return locked
	}
	return false
}

func (f *failures) reset(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.keys, key)
}

func (f *failures) purge(now time.Time) {
	for k, c := range f.keys {
		if now.Sub(c.start) > f.window && now.After(c.until) {
			delete(f.keys, k)
		}
	}
}

// rates keeps a token bucket per key.
type rates struct {
	mu    sync.Mutex
	limit rate.Limit
	burst int
	keys  map[string]*rate.Limiter
}

func newRates(perSecond float64, burst int) *rates {
	return &rates{limit: rate.Limit(perSecond), burst: burst, keys: map[string]*rate.Limiter{}}
}

func (r *rates) allow(key string) bool {
	r.mu.Lock()
	l := r.keys[key]
	if l == nil {
		if len(r.keys) >= maxTracked {
			clear(r.keys)
		}
		l = rate.NewLimiter(r.limit, r.burst)
		r.keys[key] = l
	}
	r.mu.Unlock()
	return l.Allow()
}

// SetTrustProxy makes the client address come from X-Forwarded-For, which
// only a reverse proxy in front of the server may set.
func (s *Server) SetTrustProxy(on bool) { s.trustProxy = on }

func (s *Server) clientIP(r *http.Request) string {
	if s.trustProxy {
		// The proxy appends the address it saw; anything before it came from the client.
		if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
			parts := strings.Split(xff[len(xff)-1], ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// tooMany answers 429 when the client's IP, or the login from it, is locked.
func (s *Server) tooMany(w http.ResponseWriter, r *http.Request, login string) bool {
	ip := s.clientIP(r)
	d := s.ipFails.locked(ip)
	if login != "" {
		d = max(d, s.loginFails.locked(loginKey(login, ip)))
	}
	if d == 0 {
		return false
	}
	writeRetry(w, d)
	return true
}

func (s *Server) failed(r *http.Request, login string) {
	ip := s.clientIP(r)
	if s.ipFails.fail(ip) {
		s.note(r, "", "sign_in.locked_ip", "", "")
	}
	if login != "" && s.loginFails.fail(loginKey(login, ip)) {
		s.note(r, "", "sign_in.locked", login, "")
	}
}

func loginKey(login, ip string) string { return strings.ToLower(login) + "\x00" + ip }

func writeRetry(w http.ResponseWriter, d time.Duration) {
	mins := int(d.Round(time.Minute) / time.Minute)
	w.Header().Set("Retry-After", strconv.Itoa(int(d.Seconds())+1))
	msg := "too many attempts, try again in a minute"
	if mins > 1 {
		msg = fmt.Sprintf("too many attempts, try again in %d minutes", mins)
	}
	writeError(w, http.StatusTooManyRequests, msg)
}
