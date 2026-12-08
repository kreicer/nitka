package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFailuresLockAfterMaxThenExpire(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	f := newFailures(3, 15*time.Minute)
	f.now = func() time.Time { return now }
	for range 2 {
		f.fail("k")
	}
	if f.locked("k") != 0 {
		t.Fatal("locked before the limit")
	}
	f.fail("k")
	if d := f.locked("k"); d != 15*time.Minute {
		t.Fatalf("locked for %v", d)
	}
	if f.locked("other") != 0 {
		t.Fatal("another key is locked")
	}
	now = now.Add(15*time.Minute + time.Second)
	if f.locked("k") != 0 {
		t.Fatal("still locked after the window")
	}
	f.fail("k")
	if f.locked("k") != 0 {
		t.Fatal("old failures counted again")
	}
	f.reset("k")
	if len(f.keys) != 0 {
		t.Fatal("reset kept the key")
	}
}

func TestClientIPTrustsProxyOnlyWhenTold(t *testing.T) {
	s := &Server{}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "172.18.0.5:41000"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 203.0.113.7")
	if ip := s.clientIP(r); ip != "172.18.0.5" {
		t.Fatalf("without a proxy: %s", ip)
	}
	s.SetTrustProxy(true)
	if ip := s.clientIP(r); ip != "203.0.113.7" {
		t.Fatalf("behind a proxy: %s", ip)
	}
}

func TestSetupNeedsTheLink(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	code, v := e.do(c, "POST", "/api/v1/auth/register", `{"login":"`+e.login+`","password":"secret-pass-1"}`)
	if code != 403 || !strings.Contains(v["error"].(string), "setup link") {
		t.Fatalf("register without the link: %d %v", code, v)
	}
	if code, _ := e.do(c, "POST", "/api/v1/auth/register", `{"token":"guess","login":"`+e.login+`","password":"secret-pass-1"}`); code != 403 {
		t.Fatalf("register with a wrong link: %d", code)
	}
	if code, _ := e.do(c, "GET", "/api/v1/auth/state", ""); code != 200 {
		t.Fatalf("state: %d", code)
	}
	if !strings.HasPrefix(e.h.SetupPath(), "/setup/") || len(e.h.setupToken) < 40 {
		t.Fatalf("setup path %q", e.h.SetupPath())
	}
}

func TestLoginLocksAfterWrongPasswords(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	e.do(c, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)
	wrong := `{"login":"` + e.login + `","password":"wrong-pass"}`
	right := `{"login":"` + e.login + `","password":"secret-pass-1"}`

	// A success clears the count.
	for range loginFailures - 1 {
		e.do(c, "POST", "/api/v1/auth/login", wrong)
	}
	if code, _ := e.do(c, "POST", "/api/v1/auth/login", right); code != 200 {
		t.Fatalf("login before the limit: %d", code)
	}
	for range loginFailures {
		if code, _ := e.do(c, "POST", "/api/v1/auth/login", wrong); code != 401 {
			t.Fatalf("wrong password: %d", code)
		}
	}
	code, v := e.do(c, "POST", "/api/v1/auth/login", right)
	if code != 429 || !strings.Contains(v["error"].(string), "15 minutes") {
		t.Fatalf("right password while locked: %d %v", code, v)
	}
	if code, _ := e.do(c, "POST", "/api/v1/auth/login", `{"login":"other`+e.login+`","password":"x"}`); code != 401 {
		t.Fatalf("another login from the same address: %d", code)
	}
}

func TestMCPLocksAddressAfterWrongKeys(t *testing.T) {
	e := newEnv(t)
	for range ipFailures {
		e.mcpSession("nitka_wrong")
	}
	req, _ := http.NewRequest("POST", e.srv.URL+"/mcp", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer nitka_wrong")
	resp, err := e.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("after wrong keys: %d", resp.StatusCode)
	}
}

func TestRatesAllowBurstThenLimit(t *testing.T) {
	r := newRates(1, 3)
	for i := range 3 {
		if !r.allow("k") {
			t.Fatalf("request %d of the burst refused", i)
		}
	}
	if r.allow("k") {
		t.Fatal("request over the burst allowed")
	}
	if !r.allow("other") {
		t.Fatal("another key refused")
	}
}
