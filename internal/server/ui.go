package server

import (
	"embed"
	"fmt"
	"io/fs"
	"net/http"

	"github.com/rakunlabs/ada"
	"github.com/rakunlabs/ada/handler/folder"
)

// dist is made by `make build-ui` from _ui.
//
//go:embed all:dist
var dist embed.FS

// builtAsset has a hash in its name, so it never changes.
const builtAsset = `-[\w-]{8}\.(js|css|woff2?|webp|png|svg)$`

const uiPolicy = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
	"font-src 'self'; connect-src 'self'; manifest-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

// mountUI serves the pages. Each address that is not for something else gets
// the same one, which knows what to show.
func mountUI(mux *ada.Server) error {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		return fmt.Errorf("pages; %w", err)
	}

	pages, err := folder.New(&folder.Config{
		Index: true,
		SPA:   true,
		// Embedded files have no time.
		ETag: folder.ETagStrong,
		CacheRegex: []*folder.RegexCacheStore{
			{Regex: builtAsset, CacheControl: "public, max-age=31536000, immutable"},
			{Regex: `.*`, CacheControl: "no-cache"},
		},
	})
	if err != nil {
		return fmt.Errorf("pages; %w", err)
	}
	pages.SetFs(http.FS(files))

	_, missing := fs.Stat(files, "index.html")

	mux.HandleFuncWildcard("/api/", func(w http.ResponseWriter, _ *http.Request) {
		refuse(w, http.StatusNotFound, "not_found", "There is nothing here.")
	})
	mux.HandleFuncWildcard("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			refuse(w, http.StatusNotFound, "not_found", "There is nothing here.")

			return
		}
		if missing != nil {
			http.Error(w, "this server was built without its pages, see `make build-ui`", http.StatusNotImplemented)

			return
		}

		h := w.Header()
		h.Set("Content-Security-Policy", uiPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		// Some addresses have a secret in them.
		h.Set("Referrer-Policy", "same-origin")
		pages.ServeHTTP(w, r)
	})

	return nil
}
