// Package web owns the dashboard's browser assets: the HTML template and the
// CSS/JS it links. go:embed can only reach files inside the directory of the
// package that declares it, so index.html and public/ live here next to this
// file instead of at the repository root.
package web

import (
	"embed"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed index.html public
var files embed.FS

// Index is the dashboard template. Handlers render it per request so the live
// service list always shows up.
var Index = template.Must(template.ParseFS(files, "index.html"))

var publicServer = http.FileServerFS(mustSub(files, "public"))

func mustSub(files embed.FS, dir string) fs.FS {
	sub, err := fs.Sub(files, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

// Static serves the embedded assets but never lists directories, matching
// express.static.
func Static() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		publicServer.ServeHTTP(w, r)
	})
}
