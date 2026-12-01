package main

// App updates from fixed addresses, so an app already out on someone's phone can always find the
// newest build: GET /app/latest.json says which version is here, GET /app/latest.apk is that build.
// Both need a login of any kind, a guest phone's key included. build.sh writes buzzlab.json next to
// the APK, and the deploy copies both.

import (
	"encoding/json"
	"net/http"
	"os"
)

type latest struct {
	VersionCode int    `json:"versionCode"`
	VersionName string `json:"versionName"`
	SHA256      string `json:"sha256"`
	URL         string `json:"url"`
}

func (s *server) latestInfo(w http.ResponseWriter, r *http.Request) {
	b, err := os.ReadFile(env("BUZZ_APK_INFO", "/buzzlab.json"))
	var l latest
	if err != nil || json.Unmarshal(b, &l) != nil || l.VersionCode < 1 || len(l.SHA256) != 64 {
		fail(w, 404, "no app build on this server")
		return
	}
	l.URL = "/app/latest.apk"
	writeJSON(w, 200, l)
}

func serveApk(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Content-Disposition", `attachment; filename="buzzlab.apk"`)
	http.ServeFile(w, r, env("BUZZ_APK", "/buzzlab.apk"))
}
