package main

// Phone-only invites: install and go, no Google account. The invite page offers the app download and
// an "Open Buzz Lab" link (buzzlab://invite) that hands the invite's key to the app, which swaps it
// once for a phone key of its own. That key is a guest's: it can upload drives and see, download
// and delete only the drives it uploaded. Everything else (shares, export, the dashboard, other
// people's drives) is refused. Owners see guests' drives like any other. Cancelling the invite ends
// the key; the drives it uploaded stay.

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type guestKey struct{}

// guestPrefix marks a phone key made from a phone-only invite: devices.email is "invite:<invite id>".
const guestPrefix = "invite:"

// guest is the uploader tag of a request from a guest phone, or "" for everyone with full access.
func guest(r *http.Request) string {
	g, _ := r.Context().Value(guestKey{}).(string)
	return g
}

func withGuest(r *http.Request, g string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), guestKey{}, g))
}

// guestMay lists what a guest phone can reach, updates of the app included. The handlers below these routes limit it to its own drives.
func guestMay(r *http.Request) bool {
	p := r.URL.Path
	switch r.Method {
	case "POST":
		return p == "/api/upload"
	case "GET", "HEAD":
		if p == "/api/cars" || p == "/api/drives" || p == "/app/latest.json" || p == "/app/latest.apk" {
			return true
		}
		if id, ok := strings.CutPrefix(p, "/api/drives/"); ok {
			id = strings.TrimSuffix(strings.TrimSuffix(id, "/raw.zip"), "/track")
			return idRe.MatchString(id)
		}
	case "DELETE":
		if id, ok := strings.CutPrefix(p, "/api/drives/"); ok {
			return idRe.MatchString(id)
		}
	}
	return false
}

// guestOpen is true when a guest key's invite still exists, so cancelling the invite ends the key.
func (s *server) guestOpen(e string) bool {
	id, err := strconv.ParseInt(strings.TrimPrefix(e, guestPrefix), 10, 64)
	if err != nil {
		return false
	}
	var n int
	return s.db.QueryRow(`SELECT COUNT(*) FROM invites WHERE id=? AND kind='app'`, id).Scan(&n) == nil && n > 0
}

// mayTouch is false when a guest asks for a drive it didn't upload. Not found looks the same as not yours.
func (s *server) mayTouch(r *http.Request, id string) bool {
	g := guest(r)
	if g == "" {
		return true
	}
	var n int
	return s.db.QueryRow(`SELECT COUNT(*) FROM drives WHERE id=? AND device=?`, id, g).Scan(&n) == nil && n > 0
}

// appInvite swaps an open phone-only invite's key for a guest phone key. It works once.
func (s *server) appInvite(w http.ResponseWriter, r *http.Request) {
	ip := "app:" + clientIP(r)
	if s.blocked(ip) {
		fail(w, http.StatusTooManyRequests, "too many tries, wait 10 minutes")
		return
	}
	var q struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q) != nil || !inviteRe.MatchString(q.Code) {
		s.note(ip)
		fail(w, 400, "needs the invite's code")
		return
	}
	name := deviceName(q.Name)
	var id int64
	err := s.db.QueryRow(`UPDATE invites SET email=? WHERE token=? AND kind='app' AND email='' AND expires>? RETURNING id`,
		name, hashToken(q.Code), time.Now().UnixMilli()).Scan(&id)
	if err != nil {
		s.note(ip)
		fail(w, 400, "this invite has expired or was already used, ask for a new one")
		return
	}
	tok, now := random(32), time.Now().UnixMilli()
	if _, err := s.db.Exec(`INSERT INTO devices(token,email,name,created,used) VALUES(?,?,?,?,?)`, hashToken(tok), guestPrefix+strconv.FormatInt(id, 10), name, now, now); err != nil {
		s.db.Exec(`UPDATE invites SET email='' WHERE id=?`, id) // so the link can be tried again
		fail(w, 500, "database")
		return
	}
	writeJSON(w, 200, map[string]any{"token": tok, "guest": true})
}

// inviteApk lets a phone-only invite's link download the app while the invite hasn't expired.
func (s *server) inviteApk(w http.ResponseWriter, r *http.Request) {
	tok := r.PathValue("token")
	var exp int64
	if !inviteRe.MatchString(tok) || s.db.QueryRow(`SELECT expires FROM invites WHERE token=? AND kind='app'`, hashToken(tok)).Scan(&exp) != nil || exp < time.Now().UnixMilli() {
		http.Error(w, "This invite has expired or was cancelled. Ask for a new one.", 404)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	serveApk(w, r)
}
