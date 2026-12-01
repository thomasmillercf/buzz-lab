package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func (b *browser) post(m, p, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(m, p, strings.NewReader(body))
	r.Header.Set("X-Buzz-Web", "1")
	r.Header.Set("Content-Type", "application/json")
	for _, c := range b.cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, r)
	return w
}

func TestInvites(t *testing.T) {
	s, h := mk(t)
	var verifier string
	claims := map[string]any{}
	g := fakeGoogle(t, &claims, &verifier)
	s.google = newGoogle("cid", "sec", g.URL, "https://buzz.example/", "me@example.com")
	as := func(e string) {
		claims = map[string]any{"iss": "https://accounts.google.com", "aud": "cid", "exp": time.Now().Add(time.Hour).Unix(), "email": e, "email_verified": true}
	}
	web := map[string]string{"X-Buzz-Web": "1"}

	me := &browser{h: h, cookies: map[string]*http.Cookie{}}
	as("me@example.com")
	if l := me.signIn(t, &claims, ""); l != "/" {
		t.Fatal("owner sign-in", l)
	}
	var v map[string]any
	json.Unmarshal(me.do("GET", "/api/view", web).Body.Bytes(), &v)
	if v["owner"] != true {
		t.Fatal("owner flag", v["owner"])
	}
	if c := me.do("GET", "/invites", nil).Code; c != 200 {
		t.Fatal("invites page", c)
	}
	w := me.post("POST", "/api/invites", `{"label":"Sam","days":7}`)
	var made struct {
		ID   int64  `json:"id"`
		Path string `json:"path"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &made) != nil || !strings.HasPrefix(made.Path, "/i/") {
		t.Fatal("create", w.Code, w.Body.String())
	}
	tok := strings.TrimPrefix(made.Path, "/i/")

	// a friend: the link works without signing in, and accepting it lets them in
	sam := &browser{h: h, cookies: map[string]*http.Cookie{}}
	if w := sam.do("GET", made.Path, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "Accept with Google") {
		t.Fatal("invite page", w.Code)
	}
	as("sam@example.com")
	if l := sam.signIn(t, &claims, ""); l != "/login?e=denied" {
		t.Fatal("no invite should be refused", l)
	}
	s.mu.Lock()
	s.fails = map[string][]time.Time{}
	s.mu.Unlock()
	if l := sam.signInFrom(t, "/auth/google?invite="+tok+"&next="+url.QueryEscape(made.Path), &claims, ""); l != made.Path {
		t.Fatal("accept", l)
	}
	if w := sam.do("GET", made.Path, nil); !strings.Contains(w.Body.String(), "/app.apk") {
		t.Fatal("signed-in invite page should offer the app")
	}
	json.Unmarshal(sam.do("GET", "/api/view", web).Body.Bytes(), &v)
	if v["user"] != "sam@example.com" || v["owner"] != false {
		t.Fatal("friend view", v["user"], v["owner"])
	}
	if c := sam.post("POST", "/api/invites", `{"label":"x"}`).Code; c != 403 {
		t.Fatal("a friend can't invite", c)
	}
	if c := sam.do("GET", "/app.apk", nil).Code; c == 401 || c == 302 {
		t.Fatal("friend should reach the app download", c)
	}

	// the link works once
	eve := &browser{h: h, cookies: map[string]*http.Cookie{}}
	if w := eve.do("GET", made.Path, nil); !strings.Contains(w.Body.String(), "already been accepted") {
		t.Fatal("used invite page")
	}
	as("eve@example.com")
	if l := eve.signInFrom(t, "/auth/google?invite="+tok, &claims, ""); l != "/login?e=denied" {
		t.Fatal("second use", l)
	}

	// an expired invite is refused
	w = me.post("POST", "/api/invites", `{"label":"Old","days":1}`)
	json.Unmarshal(w.Body.Bytes(), &made)
	s.db.Exec(`UPDATE invites SET expires=1 WHERE id=?`, made.ID)
	if c := eve.do("GET", made.Path, nil).Code; c != 404 {
		t.Fatal("expired page", c)
	}
	s.mu.Lock()
	s.fails = map[string][]time.Time{}
	s.mu.Unlock()
	if l := eve.signInFrom(t, "/auth/google?invite="+strings.TrimPrefix(made.Path, "/i/"), &claims, ""); l != "/login?e=denied" {
		t.Fatal("expired accepted", l)
	}

	// cancelling Sam's invite ends Sam's session
	var list []invite
	json.Unmarshal(me.do("GET", "/api/invites", web).Body.Bytes(), &list)
	if len(list) != 2 || list[1].Email != "sam@example.com" {
		t.Fatal("list", list)
	}
	if c := me.post("DELETE", "/api/invites/"+itoa(list[1].ID), "").Code; c != 204 {
		t.Fatal("delete", c)
	}
	if c := sam.do("GET", "/api/view", web).Code; c != 401 {
		t.Fatal("removed friend still in", c)
	}
	if c := me.do("GET", "/api/view", web).Code; c != 200 {
		t.Fatal("owner lost access", c)
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }
