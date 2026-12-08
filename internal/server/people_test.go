package server

import (
	"strconv"
	"strings"
	"testing"
)

func TestOwnPasswordAndLogin(t *testing.T) {
	e := newEnv(t)
	me, other := e.client(), e.client()
	e.do(me, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)
	e.do(other, "POST", "/api/v1/auth/login", `{"login":"`+e.login+`","password":"secret-pass-1"}`)

	if code, _ := e.do(me, "POST", "/api/v1/account/password", `{"current":"wrong-pass","password":"new-secret-42"}`); code != 400 {
		t.Fatalf("wrong current password: %d", code)
	}
	for _, weak := range []string{"new-secret", "newsecret42x", "short-4", "пароль-секрет-42"} {
		if code, _ := e.do(me, "POST", "/api/v1/account/password", `{"current":"secret-pass-1","password":"`+weak+`"}`); code != 400 {
			t.Fatalf("weak password %q: %d", weak, code)
		}
	}
	if code, _ := e.do(me, "POST", "/api/v1/account/login", `{"login":"ab"}`); code != 400 {
		t.Fatalf("short login: %d", code)
	}
	if code, _ := e.do(me, "POST", "/api/v1/account/password", `{"current":"secret-pass-1","password":"new-secret-42"}`); code != 200 {
		t.Fatalf("change password: %d", code)
	}
	if code, _ := e.do(me, "GET", "/api/v1/pages", ""); code != 200 {
		t.Fatalf("this session ends: %d", code)
	}
	if code, _ := e.do(other, "GET", "/api/v1/pages", ""); code != 401 {
		t.Fatalf("other session survives: %d", code)
	}

	_, v := e.do(me, "POST", "/api/v1/pages", `{"title":"Mine"}`)
	id := v["id"].(string)
	renamed := e.login + "-new"
	code, v := e.do(me, "POST", "/api/v1/account/login", `{"login":"`+renamed+`"}`)
	if code != 200 || v["user"].(map[string]any)["login"] != renamed {
		t.Fatalf("rename %d %v", code, v)
	}
	if _, v := e.do(me, "GET", "/api/v1/pages/"+id, ""); v["author"] != renamed {
		t.Fatalf("author after rename: %v", v["author"])
	}
	if code, _ := e.do(e.client(), "POST", "/api/v1/auth/login", `{"login":"`+renamed+`","password":"new-secret-42"}`); code != 200 {
		t.Fatalf("login with the new name: %d", code)
	}
}

func TestInviteRolesAuthorshipAndRemoval(t *testing.T) {
	e := newEnv(t)
	admin := e.client()
	e.do(admin, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)

	invite := func(role string) string {
		code, v := e.do(admin, "POST", "/api/v1/invites", `{"role":"`+role+`"}`)
		if code != 200 {
			t.Fatalf("invite %d %v", code, v)
		}
		return strings.TrimPrefix(v["path"].(string), "/invite/")
	}
	join := func(token, login string) (int, map[string]any) {
		return e.do(e.client(), "POST", "/api/v1/auth/invite", `{"token":"`+token+`","login":"`+login+`","password":"secret-pass-1"}`)
	}

	token := invite("editor")
	if code, v := e.do(e.client(), "GET", "/api/v1/auth/link/"+token, ""); code != 200 || v["kind"] != "invite" || v["role"] != "editor" {
		t.Fatalf("peek %d %v", code, v)
	}
	if code, _ := join(token, e.login); code != 409 {
		t.Fatalf("taken login: %d", code)
	}
	ed := e.login + "-ed"
	editor := e.client()
	code, v := e.do(editor, "POST", "/api/v1/auth/invite", `{"token":"`+token+`","login":"`+ed+`","password":"secret-pass-1"}`)
	if code != 200 || v["user"].(map[string]any)["role"] != "editor" {
		t.Fatalf("join after a failed try keeps the link usable: %d %v", code, v)
	}
	if code, _ := join(token, e.login+"-again"); code != 404 {
		t.Fatalf("used invite: %d", code)
	}
	if code, _ := e.do(editor, "GET", "/api/v1/invites", ""); code != 403 {
		t.Fatalf("editor lists invites: %d", code)
	}

	rd := e.login + "-rd"
	reader := e.client()
	e.do(reader, "POST", "/api/v1/auth/invite", `{"token":"`+invite("reader")+`","login":"`+rd+`","password":"secret-pass-1"}`)
	if code, _ := e.do(reader, "POST", "/api/v1/pages", `{"title":"Nope"}`); code != 403 {
		t.Fatalf("reader creates a page: %d", code)
	}

	_, v = e.do(admin, "GET", "/api/v1/members", "")
	ids := map[string]string{}
	for _, m := range v["members"].([]any) {
		m := m.(map[string]any)
		ids[m["login"].(string)] = strconv.Itoa(int(m["id"].(float64)))
	}
	if len(ids) != 3 {
		t.Fatalf("members %v", v)
	}
	if code, _ := e.do(admin, "POST", "/api/v1/members/"+ids[e.login]+"/role", `{"role":"editor"}`); code != 400 {
		t.Fatalf("last admin steps down: %d", code)
	}

	_, v = e.do(editor, "POST", "/api/v1/pages", `{"title":"Editor page"}`)
	id := v["id"].(string)
	if code, _ := e.do(admin, "POST", "/api/v1/pages/"+id+"/author", `{"login":"`+rd+`"}`); code != 400 {
		t.Fatalf("reader as author: %d", code)
	}
	_, v = e.do(admin, "POST", "/api/v1/pages", `{"title":"Admin page"}`)
	adminPage := v["id"].(string)
	if code, _ := e.do(editor, "POST", "/api/v1/pages/"+adminPage+"/author", `{"login":"`+ed+`"}`); code != 403 {
		t.Fatalf("editor takes a page: %d", code)
	}
	if code, _ := e.do(admin, "POST", "/api/v1/pages/"+adminPage+"/author", `{"login":"`+ed+`"}`); code != 200 {
		t.Fatalf("admin hands a page over: %d", code)
	}
	if code, _ := e.do(editor, "POST", "/api/v1/pages/"+adminPage+"/author", `{"login":"`+e.login+`"}`); code != 200 {
		t.Fatalf("author gives a page back: %d", code)
	}

	code, v = e.do(admin, "POST", "/api/v1/members/"+ids[ed]+"/reset", "{}")
	if code != 200 {
		t.Fatalf("reset link %d %v", code, v)
	}
	reset := strings.TrimPrefix(v["path"].(string), "/reset/")
	fresh := e.client()
	if code, _ := e.do(fresh, "POST", "/api/v1/auth/reset", `{"token":"`+reset+`","password":"new-secret-42"}`); code != 200 {
		t.Fatalf("reset %d", code)
	}
	if code, _ := e.do(editor, "GET", "/api/v1/pages", ""); code != 401 {
		t.Fatalf("old session survives a reset: %d", code)
	}
	if code, _ := e.do(e.client(), "POST", "/api/v1/auth/login", `{"login":"`+ed+`","password":"new-secret-42"}`); code != 200 {
		t.Fatalf("login with the new password: %d", code)
	}

	if code, _ := e.do(admin, "POST", "/api/v1/members/"+ids[ed]+"/delete", "{}"); code != 200 {
		t.Fatalf("remove %d", code)
	}
	if code, _ := e.do(fresh, "GET", "/api/v1/pages", ""); code != 401 {
		t.Fatalf("removed member keeps the session: %d", code)
	}
	_, v = e.do(admin, "GET", "/api/v1/pages/"+id, "")
	if v["author"] != e.login {
		t.Fatalf("pages of a removed member go to the admin, got %v", v["author"])
	}
	if code, _ := e.do(admin, "POST", "/api/v1/members/"+ids[e.login]+"/delete", "{}"); code != 400 {
		t.Fatalf("admin removes self: %d", code)
	}
}
