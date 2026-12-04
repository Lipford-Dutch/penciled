// Package fakeics is a local ICS feed server for tests and scripts/accept.sh.
// It serves the files of one folder; while a file <name>.fail exists beside
// <name>, that feed answers 503, so a script can switch a feed to failing.
package fakeics

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Handler serves dir. GET /<name> returns dir/<name> as text/calendar.
func Handler(dir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := path.Base(path.Clean("/" + r.URL.Path))
		if r.Method != http.MethodGet || name == "/" || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".fail") {
			http.NotFound(w, r)
			return
		}
		file := filepath.Join(dir, name)
		if _, err := os.Stat(file + ".fail"); err == nil {
			http.Error(w, "feed switched to failing", http.StatusServiceUnavailable)
			return
		}
		body, err := os.ReadFile(file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		_, _ = w.Write(body)
	})
}
