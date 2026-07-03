// Package web embeds the built frontend so one Go binary serves the SPA and
// the API from a single origin (plan §2). The Docker build overwrites the
// committed dist/ placeholder with the real Vite output.
package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed all:dist
var distFS embed.FS

// Handler serves the SPA with a client-side-routing fallback: unknown paths
// (e.g. /admin) get index.html.
func Handler() http.Handler {
	dist, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic("embedded dist missing: " + err.Error()) // build-time invariant
	}
	fileServer := http.FileServer(http.FS(dist))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			if _, err := fs.Stat(dist, r.URL.Path[1:]); err == nil {
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		http.ServeFileFS(w, r, dist, "index.html")
	})
}
