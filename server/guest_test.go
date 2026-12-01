package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// guestZip is an upload of one drive of car c, with c named name.
func guestZip(id, c, name string) []byte {
	st := empty()
	st.N[5] = 4
	sj, _ := json.Marshal(st)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for k, v := range map[string]string{
		"cars.json":                    `[{"id":"` + c + `","name":"` + name + `","tyre":""}]`,
		"drives/" + id + "/meta.json":  `{"id":"` + id + `","car":"` + c + `","start":` + id + `,"end":` + id + `,"place":"Console","note":""}`,
		"drives/" + id + "/stats.json": string(sj),
	} {
		w, _ := z.Create(k)
		io.WriteString(w, v)
	}
	z.Close()
	return b.Bytes()
}

func bearer(h http.Handler, m, p, tok string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(m, p, bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func ids(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var v struct {
		Drives []struct {
			ID string `json:"id"`
		} `json:"drives"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
		t.Fatal("drive list", w.Code, w.Body.String())
	}
	out := []string{}
	for _, d := range v.Drives {
		out = append(out, d.ID)
	}
	return strings.Join(out, ",")
}

func TestPhoneOnlyInvite(t *testing.T) {
	apk := filepath.Join(t.TempDir(), "buzzlab.apk")
	os.WriteFile(apk, []byte("apk"), 0o600)
	t.Setenv("BUZZ_APK", apk)
	s, h := mk(t)
	var verifier string
	claims := map[string]any{"iss": "https://accounts.google.com", "aud": "cid", "exp": time.Now().Add(time.Hour).Unix(), "email": "me@example.com", "email_verified": true}
	s.google = newGoogle("cid", "sec", fakeGoogle(t, &claims, &verifier).URL, "https://buzz.example/", "me@example.com")
	me := &browser{h: h, cookies: map[string]*http.Cookie{}}
	if l := me.signIn(t, &claims, ""); l != "/" {
		t.Fatal("owner sign-in", l)
	}
	// the owner's drive, and a car of theirs
	if c := do(h, "POST", "/api/upload", guestZip("1700000000001", "c1", "Mine"), "u", pw).Code; c != 200 {
		t.Fatal("owner upload", c)
	}

	w := me.post("POST", "/api/invites", `{"label":"Sam","days":7,"kind":"app"}`)
	var made struct {
		ID   int64  `json:"id"`
		Path string `json:"path"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &made) != nil {
		t.Fatal("create", w.Code, w.Body.String())
	}
	code := strings.TrimPrefix(made.Path, "/i/")

	// the link's page offers the download and the hand-off to the app, with no sign-in
	page := do(h, "GET", made.Path, nil, "", "").Body.String()
	if !strings.Contains(page, made.Path+"/app.apk") || !strings.Contains(page, "buzzlab://invite?code="+code+"&amp;server=https%3A%2F%2Fbuzz.example") || strings.Contains(page, "Accept with Google") || !strings.Contains(page, "Where you drive stays on your phone") {
		t.Fatal("phone-only invite page", page)
	}
	if w := do(h, "GET", made.Path+"/app.apk", nil, "", ""); w.Code != 200 || w.Body.String() != "apk" {
		t.Fatal("download from the invite", w.Code)
	}
	// it can't be accepted with Google instead, which would give full access
	if claimed := s.claimInvite(code, "sam@example.com"); claimed || s.allowed("sam@example.com") {
		t.Fatal("phone-only invite gave Google access")
	}

	swap := func(c string) *httptest.ResponseRecorder {
		return do(h, "POST", "/auth/app/invite", []byte(`{"code":"`+c+`","name":"Sam's phone"}`), "", "")
	}
	w = swap(code)
	var got struct {
		Token string `json:"token"`
		Guest bool   `json:"guest"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got.Token) != 43 || !got.Guest {
		t.Fatal("swap", w.Code, w.Body.String())
	}
	if c := swap(code).Code; c != 400 {
		t.Fatal("an invite sets up one phone only", c)
	}
	if p := do(h, "GET", made.Path, nil, "", "").Body.String(); !strings.Contains(p, "already been used") {
		t.Fatal("used invite page", p)
	}
	tok := got.Token

	// the guest sees none of the owner's drives or cars
	if l := ids(t, bearer(h, "GET", "/api/drives", tok, nil)); l != "" {
		t.Fatal("guest sees", l)
	}
	for _, p := range []string{"/api/drives/1700000000001", "/api/drives/1700000000001/track"} {
		if c := bearer(h, "GET", p, tok, nil).Code; c != 404 {
			t.Fatal(p, c)
		}
	}
	if c := bearer(h, "DELETE", "/api/drives/1700000000001", tok, nil).Code; c != 404 {
		t.Fatal("guest deleted the owner's drive", c)
	}
	// nor can it take the owner's drive over by sending the same id, or rename the owner's car
	if c := bearer(h, "POST", "/api/upload", tok, guestZip("1700000000001", "g1", "Theirs")).Code; c != 400 {
		t.Fatal("guest replaced the owner's drive", c)
	}
	if c := bearer(h, "POST", "/api/upload", tok, guestZip("1700000000002", "c1", "Renamed")).Code; c != 200 {
		t.Fatal("guest upload", c)
	}
	var name string
	s.db.QueryRow(`SELECT name FROM cars WHERE id='c1'`).Scan(&name)
	if name != "Mine" {
		t.Fatal("guest renamed the owner's car", name)
	}
	if c := bearer(h, "POST", "/api/upload", tok, guestZip("1700000000003", "g1", "Theirs")).Code; c != 200 {
		t.Fatal("guest upload", c)
	}
	if c := bearer(h, "POST", "/api/upload", tok, guestZip("1700000000003", "g1", "Their car")).Code; c != 200 {
		t.Fatal("guest re-sends its own drive", c)
	}

	// it sees and manages only its own
	if l := ids(t, bearer(h, "GET", "/api/drives?min_mph=0&max_mph=80", tok, nil)); l != "1700000000003,1700000000002" {
		t.Fatal("guest list", l)
	}
	if c := bearer(h, "GET", "/api/drives/1700000000003", tok, nil).Code; c != 200 {
		t.Fatal("guest's own drive", c)
	}
	if b := bearer(h, "GET", "/api/cars", tok, nil).Body.String(); !strings.Contains(b, "Their car") || strings.Contains(b, `"drives":2`) {
		t.Fatal("guest cars", b)
	}
	for _, x := range [][2]string{{"GET", "/api/export.zip"}, {"GET", "/api/shares"}, {"POST", "/api/shares"}, {"GET", "/api/view"}, {"GET", "/api/average?car=c1"}, {"GET", "/api/invites"}, {"GET", "/app.apk"}, {"GET", "/"}} {
		if c := bearer(h, x[0], x[1], tok, nil).Code; c != 403 {
			t.Fatal("guest reached", x, c)
		}
	}
	if c := bearer(h, "DELETE", "/api/drives/1700000000002", tok, nil).Code; c != 204 {
		t.Fatal("guest deletes its own drive", c)
	}

	// the owner sees everyone's drives, and re-sending a guest's drive doesn't take it from them
	if l := ids(t, do(h, "GET", "/api/drives?min_mph=0&max_mph=80", nil, "u", pw)); l != "1700000000003,1700000000001" {
		t.Fatal("owner list", l)
	}
	do(h, "POST", "/api/upload", guestZip("1700000000003", "g1", "Their car"), "u", pw)
	if l := ids(t, bearer(h, "GET", "/api/drives?min_mph=0&max_mph=80", tok, nil)); l != "1700000000003" {
		t.Fatal("guest lost its drive", l)
	}

	// cancelling the invite ends the key; the drives stay
	if c := me.post("DELETE", "/api/invites/"+itoa(made.ID), "").Code; c != 204 {
		t.Fatal("cancel", c)
	}
	if c := bearer(h, "GET", "/api/drives", tok, nil).Code; c != 401 {
		t.Fatal("key still works", c)
	}
	if l := ids(t, do(h, "GET", "/api/drives?min_mph=0&max_mph=80", nil, "u", pw)); l != "1700000000003,1700000000001" {
		t.Fatal("drives after cancel", l)
	}

	// a Google invite can't be swapped for a phone key, and a missing kind still means Google
	w = me.post("POST", "/api/invites", `{"label":"Jo","days":7}`)
	json.Unmarshal(w.Body.Bytes(), &made)
	if c := swap(strings.TrimPrefix(made.Path, "/i/")).Code; c != 400 {
		t.Fatal("Google invite swapped", c)
	}
	if c := me.post("POST", "/api/invites", `{"label":"Jo","kind":"admin"}`).Code; c != 400 {
		t.Fatal("bad kind", c)
	}
}

func TestLatestApp(t *testing.T) {
	dir := t.TempDir()
	apk, info := filepath.Join(dir, "buzzlab.apk"), filepath.Join(dir, "buzzlab.json")
	os.WriteFile(apk, []byte("apk"), 0o600)
	t.Setenv("BUZZ_APK", apk)
	t.Setenv("BUZZ_APK_INFO", info)
	s, h := mk(t)
	if c := do(h, "GET", "/app/latest.json", nil, "", "").Code; c != 401 {
		t.Fatal("needs a login", c)
	}
	if c := do(h, "GET", "/app/latest.json", nil, "u", pw).Code; c != 404 {
		t.Fatal("no build yet", c)
	}
	os.WriteFile(info, []byte(`{"versionCode":39,"versionName":"3.9","sha256":"`+strings.Repeat("a", 64)+`"}`), 0o600)
	w := do(h, "GET", "/app/latest.json", nil, "u", pw)
	var l latest
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &l) != nil || l.VersionCode != 39 || l.URL != "/app/latest.apk" {
		t.Fatal("latest", w.Code, w.Body.String())
	}
	// a guest phone can update itself too
	s.db.Exec(`INSERT INTO invites(token,label,kind,email,created,expires) VALUES('x','Sam','app','phone',0,0)`)
	var id int64
	s.db.QueryRow(`SELECT id FROM invites WHERE token='x'`).Scan(&id)
	tok := random(32)
	s.db.Exec(`INSERT INTO devices(token,email,name,created,used) VALUES(?,?,?,0,0)`, hashToken(tok), guestPrefix+itoa(id), "phone")
	if c := bearer(h, "GET", "/app/latest.json", tok, nil).Code; c != 200 {
		t.Fatal("guest latest.json", c)
	}
	if w := bearer(h, "GET", "/app/latest.apk", tok, nil); w.Code != 200 || w.Body.String() != "apk" {
		t.Fatal("guest latest.apk", w.Code)
	}
}
