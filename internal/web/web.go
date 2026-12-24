// Package web serves the Typod frontend and the podcast data it loads.
package web

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/pglevy/typod/internal/library"
)

// Cache-Control values. s-maxage and stale-if-error are for the CDN in front of
// the server; Vercel's removes them before the response reaches the browser.
const (
	cacheForever = "public, max-age=31536000, immutable"
	cacheArtwork = "public, max-age=86400, s-maxage=604800"
	cacheBriefly = "public, max-age=0, s-maxage=900"
	revalidate   = "public, max-age=0, must-revalidate"
)

type server struct {
	lib *library.Library
}

// Handler serves the built frontend in dist, and the data in lib under /data/.
func Handler(lib *library.Library, dist fs.FS) http.Handler {
	s := &server{lib}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /data/episodes.json", s.episodes)
	mux.HandleFunc("GET /data/artwork/{file}", s.artwork)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	mux.Handle("GET /", static(dist))
	return mux
}

func static(dist fs.FS) http.Handler {
	files := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Vite puts a hash of the contents in the name of everything in assets/.
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", cacheForever)
		} else {
			w.Header().Set("Cache-Control", revalidate)
		}
		files.ServeHTTP(w, r)
	})
}

func (s *server) episodes(w http.ResponseWriter, r *http.Request) {
	snap, err := s.lib.Current()
	if err != nil {
		unavailable(w)
		return
	}
	// The CDN keeps this until the feeds are next due to be fetched, and after
	// that falls back on it for a day if they can't be.
	fresh := max(1, int(time.Until(snap.Expires).Seconds()))
	w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=0, s-maxage=%d, stale-if-error=86400", fresh))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sha256.Sum256(snap.Episodes)))
	http.ServeContent(w, r, "", snap.Updated, bytes.NewReader(snap.Episodes))
}

// artwork serves <feed ID>-48.webp and <feed ID>-96.webp.
func (s *server) artwork(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	size := 96
	id, ok := strings.CutSuffix(file, "-96.webp")
	if !ok {
		size = 48
		if id, ok = strings.CutSuffix(file, "-48.webp"); !ok {
			http.NotFound(w, r)
			return
		}
	}

	url, err := s.lib.ImageURL(r.Context(), id)
	if errors.Is(err, library.ErrNoArtwork) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("could not find artwork", "err", err)
		unavailable(w)
		return
	}
	thumb, err := s.lib.Thumbnail(r.Context(), url, size)
	if err != nil {
		// The browser may still be able to show the original.
		slog.Warn("could not make thumbnail", "err", err)
		w.Header().Set("Cache-Control", cacheBriefly)
		http.Redirect(w, r, url, http.StatusFound)
		return
	}
	w.Header().Set("Cache-Control", cacheArtwork)
	w.Header().Set("Content-Type", "image/webp")
	w.Write(thumb)
}

func unavailable(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "The podcast feeds could not be fetched.", http.StatusBadGateway)
}
