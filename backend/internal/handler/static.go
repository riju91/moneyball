package handler

import (
	"net/http"
	"path"
	"path/filepath"
	"strings"
)

// spaHandler serves a built single-page app from dir: real files as they are
// (hashed assets cached for a year), any other GET path falls back to index.html so
// client-side routes survive a reload. Unknown API paths stay a JSON 404.
func spaHandler(dir string) http.HandlerFunc {
	fsys := http.Dir(dir)
	files := http.FileServer(fsys)
	index := filepath.Join(dir, "index.html")
	return func(w http.ResponseWriter, r *http.Request) {
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) || strings.HasPrefix(r.URL.Path, "/api/") {
			writeJSON(w, http.StatusNotFound, errorBody{errorDetail{Code: "NOT_FOUND", Message: "resource not found"}})
			return
		}
		p := path.Clean("/" + r.URL.Path)
		if f, err := fsys.Open(p); err == nil {
			st, serr := f.Stat()
			f.Close()
			if serr == nil && !st.IsDir() {
				if strings.HasPrefix(p, "/assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, index)
	}
}
