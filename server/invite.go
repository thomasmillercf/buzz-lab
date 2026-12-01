package main

// Invites. An owner (an address in BUZZ_GOOGLE_EMAILS) makes a link and sends it to a friend. The
// first Google account to accept it gets the same shared access as the owners: the web dashboard,
// the app download and app sign-in. Cancelling the invite ends that access, sessions and app keys too.
// Only owners can make or cancel invites. A phone-only invite (kind 'app', guest.go) skips Google:
// it gives a phone a guest key that uploads and sees only its own drives.

import (
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const inviteSchema = `CREATE TABLE IF NOT EXISTS invites(id INTEGER PRIMARY KEY,token TEXT NOT NULL UNIQUE,label TEXT NOT NULL,email TEXT NOT NULL DEFAULT '',created INTEGER NOT NULL,expires INTEGER NOT NULL);`

var inviteRe = regexp.MustCompile(`^[A-Za-z0-9_-]{32}$`)

// owner can manage invites. Owners come from the server's settings, never from an invite.
func (s *server) owner(email string) bool { return s.google != nil && s.google.emails[email] }

// allowed is false once an address leaves the allowlist or its invite is cancelled, which ends its
// sessions and app keys too.
func (s *server) allowed(email string) bool {
	if s.google == nil || email == "" {
		return false
	}
	if s.google.emails[email] {
		return true
	}
	var n int
	return s.db.QueryRow(`SELECT COUNT(*) FROM invites WHERE email=? AND kind='google'`, email).Scan(&n) == nil && n > 0
}

// claimInvite gives email the invite's access, if the invite is still open.
func (s *server) claimInvite(tok, email string) bool {
	if !inviteRe.MatchString(tok) {
		return false
	}
	x, err := s.db.Exec(`UPDATE invites SET email=? WHERE token=? AND kind='google' AND email='' AND expires>?`, email, hashToken(tok), time.Now().UnixMilli())
	if err != nil {
		return false
	}
	n, _ := x.RowsAffected()
	return n == 1
}

// ownerOnly is for the invite pages and API: a web session of an owner.
func (s *server) ownerOnly(w http.ResponseWriter, r *http.Request) bool {
	if e, ok := s.sessionEmail(r); ok && s.owner(e) {
		return true
	}
	fail(w, http.StatusForbidden, "only the server's owners can manage invites")
	return false
}

type invite struct {
	ID      int64  `json:"id"`
	Label   string `json:"label"`
	Kind    string `json:"kind"`
	Email   string `json:"email"` // who accepted: a Google address, or the phone's name for kind 'app'
	Created int64  `json:"created"`
	Expires int64  `json:"expires"`
}

func (s *server) inviteList(w http.ResponseWriter, r *http.Request) {
	if !s.ownerOnly(w, r) {
		return
	}
	rows, err := s.db.Query(`SELECT id,label,kind,email,created,expires FROM invites ORDER BY id DESC`)
	if err != nil {
		fail(w, 500, "database")
		return
	}
	defer rows.Close()
	out := []invite{}
	for rows.Next() {
		var i invite
		if rows.Scan(&i.ID, &i.Label, &i.Kind, &i.Email, &i.Created, &i.Expires) == nil {
			out = append(out, i)
		}
	}
	writeJSON(w, 200, out)
}

func (s *server) inviteCreate(w http.ResponseWriter, r *http.Request) {
	if !s.ownerOnly(w, r) {
		return
	}
	var q struct {
		Label string `json:"label"`
		Days  int    `json:"days"`
		Kind  string `json:"kind"` // "app" (phone only, no sign-in) or "google" (the default: full access)
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q) != nil {
		fail(w, 400, "not valid JSON")
		return
	}
	q.Label = deviceName(q.Label)
	if q.Days == 0 {
		q.Days = 7
	}
	if q.Kind == "" {
		q.Kind = "google"
	}
	if q.Kind != "google" && q.Kind != "app" {
		fail(w, 400, "kind is app or google")
		return
	}
	if q.Days < 1 || q.Days > 30 {
		fail(w, 400, "an invite lasts 1 to 30 days")
		return
	}
	tok, now := random(24), time.Now()
	x, err := s.db.Exec(`INSERT INTO invites(token,label,kind,created,expires) VALUES(?,?,?,?,?)`, hashToken(tok), q.Label, q.Kind, now.UnixMilli(), now.AddDate(0, 0, q.Days).UnixMilli())
	if err != nil {
		fail(w, 500, "database")
		return
	}
	id, _ := x.LastInsertId()
	writeJSON(w, 200, map[string]any{"id": id, "path": "/i/" + tok})
}

// inviteDelete cancels an invite. If it was accepted, that person can no longer get in.
func (s *server) inviteDelete(w http.ResponseWriter, r *http.Request) {
	if !s.ownerOnly(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, 404, "no such invite")
		return
	}
	var email, kind string
	if s.db.QueryRow(`DELETE FROM invites WHERE id=? RETURNING email,kind`, id).Scan(&email, &kind) != nil {
		fail(w, 404, "no such invite")
		return
	}
	if kind == "app" { // its guest key stops working; the drives it uploaded stay
		s.db.Exec(`DELETE FROM devices WHERE email=?`, guestPrefix+strconv.FormatInt(id, 10))
	} else if email != "" && !s.allowed(email) {
		s.db.Exec(`DELETE FROM sessions WHERE email=?`, email)
		s.db.Exec(`DELETE FROM devices WHERE email=?`, email)
	}
	w.WriteHeader(204)
}

const invitePage = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex,nofollow"><title>Buzz Lab invite</title>
<style>:root{color-scheme:dark;--bg:#021b29;--card:#043349;--fg:#f2f0ea;--mu:#9db6c3;--ac:#ff803a;--ln:#14506c;--deep:#01131d}*{box-sizing:border-box}body{margin:0;min-height:100vh;display:grid;place-items:center;background:var(--bg);color:var(--fg);font:16px/1.5 system-ui,sans-serif;padding:16px}main{width:100%;max-width:420px;background:var(--card);border:1px solid var(--ln);border-radius:12px;padding:28px 24px;display:grid;gap:14px}h1{margin:0;font-size:28px}h1 span{color:var(--ac)}h2{margin:8px 0 0;font-size:18px}p,li{margin:0;color:var(--mu)}b{color:var(--fg)}ol{margin:0;padding-left:20px;display:grid;gap:6px}a.b{display:grid;place-items:center;min-height:48px;border-radius:8px;background:var(--ac);color:var(--deep);font-weight:600;text-decoration:none}a.o{display:grid;place-items:center;min-height:44px;border-radius:8px;border:1px solid var(--ln);color:var(--fg);text-decoration:none}</style></head><body><main>
<h1>Buzz <span>Lab</span></h1>{{BODY}}
</main></body></html>`

func invitePart(body string) string { return strings.Replace(invitePage, "{{BODY}}", body, 1) }

// inviteView is the page the link opens. It walks the friend through accepting, installing and signing in.
func (s *server) inviteView(w http.ResponseWriter, r *http.Request) {
	tok := r.PathValue("token")
	shareHeaders(w, "none")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	var email, kind string
	var exp int64
	found := inviteRe.MatchString(tok) && s.db.QueryRow(`SELECT email,expires,kind FROM invites WHERE token=?`, hashToken(tok)).Scan(&email, &exp, &kind) == nil
	here := "/i/" + tok
	if found && kind == "app" {
		s.appInviteView(w, tok, email, exp)
		return
	}
	if who, ok := s.sessionEmail(r); ok {
		io.WriteString(w, invitePart(`<p>You're signed in as <b>`+html.EscapeString(who)+`</b>.</p>
<h2>1. Install the app</h2><a class="b" href="/app.apk">Download Buzz Lab for Android</a>
<p>Open the download. Android asks whether your browser may install apps: allow it, then tap Install.</p>
<h2>2. Sign the app in</h2><ol><li>Open Buzz Lab and tap <b>Sign in with Google</b>.</li><li>Tap <b>Allow</b> on the page that opens.</li></ol>
<p>Drives you record are backed up to this server and shared with everyone on it.</p>
<a class="o" href="/">See the drives on the web</a>`))
		return
	}
	switch {
	case !found || (email == "" && exp < time.Now().UnixMilli()):
		w.WriteHeader(404)
		io.WriteString(w, invitePart(`<p>This invite has expired or was cancelled. Ask for a new one.</p>`))
	case email != "":
		io.WriteString(w, invitePart(`<p>This invite has already been accepted. If it was you, sign in with the same Google account.</p>
<a class="b" href="/auth/google?next=`+url.QueryEscape(here)+`">Sign in with Google</a>`))
	default:
		io.WriteString(w, invitePart(`<p>You've been invited to Buzz Lab. It records how a car vibrates on a drive and shows the results.</p>
<p>Accept with your Google account, then install the Android app. Your drives will be shared with everyone on this server.</p>
<a class="b" href="/auth/google?invite=`+tok+`&amp;next=`+url.QueryEscape(here)+`">Accept with Google</a>
<p>This invite works once, until `+time.UnixMilli(exp).Format("2 January")+`.</p>`))
	}
}

// appInviteView is a phone-only invite's page: download, install, then open the app with the key.
func (s *server) appInviteView(w http.ResponseWriter, tok, email string, exp int64) {
	switch {
	case email != "":
		io.WriteString(w, invitePart(`<p>This invite has already been used to set up a phone. Ask for a new one if you need it again.</p>`))
	case exp < time.Now().UnixMilli():
		w.WriteHeader(404)
		io.WriteString(w, invitePart(`<p>This invite has expired. Ask for a new one.</p>`))
	default:
		open := "buzzlab://invite?" + url.Values{"code": {tok}, "server": {s.google.base}}.Encode()
		io.WriteString(w, invitePart(`<p>You've been invited to Buzz Lab. It records how a car vibrates on a drive. Your drives are backed up to this server automatically, and no account is needed.</p>
<h2>1. Install the app</h2><a class="b" href="/i/`+tok+`/app.apk">Download Buzz Lab for Android</a>
<p>Open the download. Android asks whether your browser may install apps: allow it, then tap Install.</p>
<h2>2. Connect it</h2><a class="b" href="`+html.EscapeString(open)+`">Open Buzz Lab</a>
<p>Come back to this page once it's installed and tap Open Buzz Lab. That's all: drives you record upload by themselves.</p>
<p><b>Where you drive stays on your phone.</b> Only speed and the vibration results are uploaded, unless you choose to share routes too. The app asks when it connects, and you can change it in Settings.</p>
<p>You'll see only your own drives. The server's owner sees them too. This invite works once, until `+time.UnixMilli(exp).Format("2 January")+`.</p>`))
	}
}

// invitesView is the owners' page for making and cancelling invites.
func (s *server) invitesView(w http.ResponseWriter, r *http.Request) {
	if !s.ownerOnly(w, r) {
		return
	}
	n := random(16)
	shareHeaders(w, n)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	io.WriteString(w, strings.ReplaceAll(invitesPage, "{{NONCE}}", n))
}

const invitesPage = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex,nofollow"><title>Buzz Lab invites</title>
<style>:root{color-scheme:dark;--bg:#021b29;--card:#043349;--fg:#f2f0ea;--mu:#9db6c3;--ac:#ff803a;--ln:#14506c;--deep:#01131d}*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.5 system-ui,sans-serif;padding:16px}main{max-width:640px;margin:0 auto;display:grid;gap:16px}a{color:var(--ac)}h1{margin:0}p{margin:0;color:var(--mu)}.c{background:var(--card);border:1px solid var(--ln);border-radius:12px;padding:16px;display:grid;gap:10px}label{display:grid;gap:4px;color:var(--mu)}input,select{font:inherit;padding:10px;border-radius:8px;border:1px solid var(--ln);background:var(--deep);color:var(--fg)}button{font:600 16px system-ui,sans-serif;min-height:44px;border-radius:8px;border:0;background:var(--ac);color:var(--deep);cursor:pointer;padding:0 16px}button.o{background:transparent;color:var(--fg);border:1px solid var(--ln);font-weight:500}#link{word-break:break-all;color:var(--fg)}.r{display:flex;gap:8px;flex-wrap:wrap;align-items:center;justify-content:space-between}</style></head><body><main>
<p><a href="/">All drives</a></p><h1>Invite someone</h1>
<p>An invite link works once. Cancel it here to take access away.</p>
<form class="c" id="f"><label>Who is it for?<input id="who" maxlength="60" placeholder="Sam" required></label><label>What can they do?<select id="kind"><option value="app" selected>Phone only: install and go, no sign-in. They see only their own drives.</option><option value="google">Everything, like you: Google sign-in. They see and can delete all drives.</option></select></label><label>Link works for<select id="days"><option value="1">1 day</option><option value="7" selected>7 days</option><option value="30">30 days</option></select></label><button>Make invite link</button></form>
<div class="c" id="made" hidden><p>Send this link. It's only shown now.</p><p id="link"></p><div class="r"><button id="share" type="button">Share</button><button id="copy" type="button" class="o">Copy</button></div></div>
<h2>Invites</h2><div id="list"><p>Loading...</p></div>
</main><script nonce="{{NONCE}}">
const $=i=>document.getElementById(i),H={'X-Buzz-Web':'1','Content-Type':'application/json'};
const day=t=>new Date(t).toLocaleDateString(undefined,{day:'numeric',month:'short'});
async function load(){const r=await fetch('/api/invites',{headers:H,cache:'no-store'}),l=$('list');l.textContent='';if(!r.ok){l.textContent='Could not load invites.';return}const a=await r.json();if(!a.length){const p=document.createElement('p');p.textContent='No invites yet.';l.append(p);return}
a.forEach(i=>{const d=document.createElement('div'),p=document.createElement('p'),b=document.createElement('button');d.className='c r';p.textContent=i.label+(i.kind==='app'?' (phone only)':'')+': '+(i.email?(i.kind==='app'?'set up on '+i.email:'accepted by '+i.email):(i.expires<Date.now()?'expired':'not used yet, works until '+day(i.expires)));b.className='o';b.type='button';b.textContent=i.email?'Remove access':'Cancel';b.onclick=async()=>{if(i.email&&!confirm('Remove access for '+i.email+'? '+(i.kind==='app'?'That phone stops uploading. Its drives stay here.':'They are signed out on the web and in the app.')))return;await fetch('/api/invites/'+i.id,{method:'DELETE',headers:H});load()};d.append(p,b);l.append(d)})}
$('f').onsubmit=async e=>{e.preventDefault();const r=await fetch('/api/invites',{method:'POST',headers:H,body:JSON.stringify({label:$('who').value,days:+$('days').value,kind:$('kind').value})}),j=await r.json().catch(()=>({}));if(!r.ok){alert(j.error||'Could not make the invite.');return}const u=location.origin+j.path;$('link').textContent=u;$('made').hidden=false;$('share').hidden=!navigator.share;$('share').onclick=()=>navigator.share({title:'Buzz Lab',text:'Join my Buzz Lab',url:u}).catch(()=>{});$('copy').onclick=()=>navigator.clipboard.writeText(u).then(()=>$('copy').textContent='Copied');$('copy').textContent='Copy';$('f').reset();load()};
load();
</script></body></html>`
