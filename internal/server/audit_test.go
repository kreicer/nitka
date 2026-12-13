package server

import (
	"strconv"
	"strings"
	"testing"
)

func TestAuditLog(t *testing.T) {
	e := newEnv(t)
	admin := e.client()
	e.do(admin, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)
	_, v := e.do(admin, "POST", "/api/v1/invites", `{"role":"editor"}`)
	member, login := e.client(), "m"+e.login
	e.do(member, "POST", "/api/v1/auth/invite", `{"token":"`+strings.TrimPrefix(v["path"].(string), "/invite/")+`","login":"`+login+`","password":"secret-pass-1"}`)
	_, ms := e.do(admin, "GET", "/api/v1/members", "")
	var id string
	for _, m := range ms["members"].([]any) {
		if m := m.(map[string]any); m["login"] == login {
			id = strconv.Itoa(int(m["id"].(float64)))
		}
	}
	e.do(admin, "POST", "/api/v1/members/"+id+"/role", `{"role":"reader"}`)
	_, k := e.do(member, "POST", "/api/v1/keys", `{}`)
	key := k["key"].(map[string]any)["name"].(string)
	for range loginFailures {
		e.do(e.client(), "POST", "/api/v1/auth/login", `{"login":"`+login+`","password":"wrong-pass-1!"}`)
	}

	if n, _ := e.do(member, "GET", "/api/v1/audit", ""); n != 403 {
		t.Fatalf("a member read the log: %d", n)
	}
	n, v := e.do(admin, "GET", "/api/v1/audit", "")
	if n != 200 || v["days"].(float64) != 365 {
		t.Fatalf("log %d %v", n, v)
	}
	var got []string
	for _, x := range v["entries"].([]any) {
		x := x.(map[string]any)
		got = append(got, x["actor"].(string)+" "+x["action"].(string)+" "+x["target"].(string)+" "+x["detail"].(string))
		if x["ip"] == "" {
			t.Fatalf("no ip in %v", x)
		}
	}
	want := []string{
		" sign_in.locked " + login + " ",
		login + " key.create " + key + " read",
		e.login + " member.role " + login + " editor → reader",
		login + " member.join  editor",
		e.login + " invite.create  editor",
		e.login + " member.join  admin",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("log:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	_, v = e.do(admin, "GET", "/api/v1/audit?who="+login, "")
	if len(v["entries"].([]any)) != 4 {
		t.Fatalf("entries of %s: %v", login, v["entries"])
	}
	if n, _ := e.do(admin, "PUT", "/api/v1/audit/settings", `{"days":0}`); n != 400 {
		t.Fatalf("zero days accepted: %d", n)
	}
	if n, _ := e.do(admin, "PUT", "/api/v1/audit/settings", `{"days":null}`); n != 200 {
		t.Fatalf("keep forever: %d", n)
	}
	if err := e.h.PruneAudit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, v = e.do(admin, "GET", "/api/v1/audit", ""); v["days"] != nil || len(v["entries"].([]any)) != 7 {
		t.Fatalf("after keep forever %v", v)
	}
}
