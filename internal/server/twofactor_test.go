package server

import (
	"encoding/base32"
	"net/http"
	"strings"
	"testing"
	"time"

	"nitka/internal/totp"
)

// turnOn2FA sets up two-factor sign-in for the client and returns the secret
// and the backup codes.
func turnOn2FA(t *testing.T, e *env, c *http.Client) ([]byte, []string) {
	t.Helper()
	code, v := e.do(c, "POST", "/api/v1/account/2fa/setup", `{}`)
	if code != 200 || !strings.HasPrefix(v["uri"].(string), "otpauth://totp/") {
		t.Fatalf("setup %d %v", code, v)
	}
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(v["secret"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := e.do(c, "POST", "/api/v1/account/2fa/enable", `{"code":"000000"}`); code != 400 {
		t.Fatalf("a wrong code turned it on: %d", code)
	}
	code, v = e.do(c, "POST", "/api/v1/account/2fa/enable", `{"code":"`+totp.Code(secret, totp.Step(time.Now())-1)+`"}`)
	if code != 200 {
		t.Fatalf("enable %d %v", code, v)
	}
	var codes []string
	for _, c := range v["codes"].([]any) {
		codes = append(codes, c.(string))
	}
	if len(codes) != backupCodes {
		t.Fatalf("backup codes %v", codes)
	}
	return secret, codes
}

func TestTwoFactorSignIn(t *testing.T) {
	e := newEnv(t)
	me := e.client()
	e.do(me, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)
	secret, codes := turnOn2FA(t, e, me)
	if _, v := e.do(me, "GET", "/api/v1/auth/state", ""); v["user"].(map[string]any)["two_factor"] != true {
		t.Fatalf("state %v", v)
	}

	signIn := func() (*http.Client, string) {
		c := e.client()
		code, v := e.do(c, "POST", "/api/v1/auth/login", `{"login":"`+e.login+`","password":"secret-pass-1"}`)
		if code != 200 || v["two_factor"] != true || v["user"] != nil {
			t.Fatalf("password alone %d %v", code, v)
		}
		if code, _ := e.do(c, "GET", "/api/v1/pages", ""); code != 401 {
			t.Fatalf("pages before the code: %d", code)
		}
		return c, v["challenge"].(string)
	}
	codeFor := func(challenge, code string) int {
		n, _ := e.do(e.client(), "POST", "/api/v1/auth/code", `{"challenge":"`+challenge+`","code":"`+code+`"}`)
		return n
	}

	c, ch := signIn()
	if n := codeFor(ch, "000000"); n != 401 {
		t.Fatalf("wrong code: %d", n)
	}
	now := totp.Code(secret, totp.Step(time.Now()))
	if n, _ := e.do(c, "POST", "/api/v1/auth/code", `{"challenge":"`+ch+`","code":"`+now+`"}`); n != 200 {
		t.Fatalf("right code: %d", n)
	}
	if code, _ := e.do(c, "GET", "/api/v1/pages", ""); code != 200 {
		t.Fatalf("pages after the code: %d", code)
	}
	if n := codeFor(ch, now); n != 401 {
		t.Fatalf("a used challenge works again: %d", n)
	}
	_, ch = signIn()
	if n := codeFor(ch, now); n != 401 {
		t.Fatalf("the same code works twice: %d", n)
	}
	if n := codeFor(ch, strings.ToUpper(codes[0])); n != 200 {
		t.Fatalf("backup code: %d", n)
	}
	_, ch = signIn()
	if n := codeFor(ch, codes[0]); n != 401 {
		t.Fatalf("a backup code works twice: %d", n)
	}

	// New backup codes and turning it off need the password and a code.
	if n, _ := e.do(me, "POST", "/api/v1/account/2fa/codes", `{"password":"wrong","code":"`+codes[1]+`"}`); n != 400 {
		t.Fatalf("new codes with a wrong password: %d", n)
	}
	n, v := e.do(me, "POST", "/api/v1/account/2fa/codes", `{"password":"secret-pass-1","code":"`+codes[1]+`"}`)
	if n != 200 || len(v["codes"].([]any)) != backupCodes {
		t.Fatalf("new codes %d %v", n, v)
	}
	if n, _ := e.do(me, "POST", "/api/v1/account/2fa/disable", `{"password":"secret-pass-1","code":"`+codes[2]+`"}`); n != 401 {
		t.Fatalf("an old backup code after new ones: %d", n)
	}
	fresh := v["codes"].([]any)[0].(string)
	if n, _ := e.do(me, "POST", "/api/v1/account/2fa/disable", `{"password":"secret-pass-1","code":"`+fresh+`"}`); n != 200 {
		t.Fatalf("disable: %d", n)
	}
	if n, v := e.do(e.client(), "POST", "/api/v1/auth/login", `{"login":"`+e.login+`","password":"secret-pass-1"}`); n != 200 || v["user"] == nil {
		t.Fatalf("login after disable %d %v", n, v)
	}
}

func TestTwoFactorRequiredAndReset(t *testing.T) {
	e := newEnv(t)
	admin := e.client()
	e.do(admin, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)
	_, v := e.do(admin, "POST", "/api/v1/invites", `{"role":"editor"}`)
	member, login := e.client(), "m"+e.login
	e.do(member, "POST", "/api/v1/auth/invite", `{"token":"`+strings.TrimPrefix(v["path"].(string), "/invite/")+`","login":"`+login+`","password":"secret-pass-1"}`)

	if n, _ := e.do(admin, "POST", "/api/v1/settings/2fa", `{"required":true}`); n != 400 {
		t.Fatalf("an admin without 2FA required it: %d", n)
	}
	turnOn2FA(t, e, admin)
	if n, v := e.do(member, "GET", "/api/v1/auth/state", ""); n != 200 || v["two_factor_due"] != false {
		t.Fatalf("due before it is required %d %v", n, v)
	}
	if n, _ := e.do(admin, "POST", "/api/v1/settings/2fa", `{"required":true}`); n != 200 {
		t.Fatalf("require: %d", n)
	}
	if n, v := e.do(member, "GET", "/api/v1/auth/state", ""); n != 200 || v["two_factor_due"] != true {
		t.Fatalf("not due when required %d %v", n, v)
	}
	if n, v := e.do(member, "GET", "/api/v1/pages", ""); n != 403 || v["reason"] != "2fa_required" {
		t.Fatalf("pages without 2FA %d %v", n, v)
	}
	secret, _ := turnOn2FA(t, e, member)
	if n, _ := e.do(member, "GET", "/api/v1/pages", ""); n != 200 {
		t.Fatalf("pages with 2FA: %d", n)
	}
	if n, _ := e.do(member, "POST", "/api/v1/account/2fa/disable", `{"password":"secret-pass-1","code":"`+totp.Code(secret, totp.Step(time.Now())+1)+`"}`); n != 403 {
		t.Fatalf("turned off while required: %d", n)
	}

	// A reset link asks for the code too; an admin can turn 2FA off for someone who lost it.
	_, ms := e.do(admin, "GET", "/api/v1/members", "")
	var id string
	for _, m := range ms["members"].([]any) {
		if m := m.(map[string]any); m["login"] == login {
			id = jsonNumber(m["id"].(float64))
			if m["two_factor"] != true {
				t.Fatalf("member list: %v", m)
			}
		}
	}
	_, v = e.do(admin, "POST", "/api/v1/members/"+id+"/reset", `{}`)
	n, v := e.do(e.client(), "POST", "/api/v1/auth/reset", `{"token":"`+strings.TrimPrefix(v["path"].(string), "/reset/")+`","password":"new-secret-42"}`)
	if n != 200 || v["two_factor"] != true {
		t.Fatalf("reset link skipped the code %d %v", n, v)
	}
	if n, _ := e.do(admin, "POST", "/api/v1/members/"+id+"/reset-2fa", `{}`); n != 200 {
		t.Fatalf("reset 2FA: %d", n)
	}
	n, v = e.do(e.client(), "POST", "/api/v1/auth/login", `{"login":"`+login+`","password":"new-secret-42"}`)
	if n != 200 || v["user"] == nil {
		t.Fatalf("login after reset %d %v", n, v)
	}
}
