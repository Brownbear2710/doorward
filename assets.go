package main

import (
	"embed"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed web/index.html web/public
var webFiles embed.FS

var (
	indexTemplate = template.Must(template.ParseFS(webFiles, "web/index.html"))
	publicServer  = http.FileServerFS(mustSub(webFiles, "web/public"))
)

func mustSub(files embed.FS, dir string) fs.FS {
	sub, err := fs.Sub(files, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

// staticHandler serves the embedded assets but never lists directories,
// matching express.static.
func staticHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		publicServer.ServeHTTP(w, r)
	})
}
