package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pglevy/typod/internal/library"
)

func newSite(t *testing.T, listPath string) http.Handler {
	var art bytes.Buffer
	if err := png.Encode(&art, image.NewRGBA(image.Rect(0, 0, 100, 100))); err != nil {
		t.Fatal(err)
	}
	var feeds *httptest.Server
	feeds = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			fmt.Fprintf(w, "%[1]s/good\n%[1]s/bad\n", feeds.URL)
		case "/good", "/bad":
			name := r.URL.Path[1:]
			fmt.Fprintf(w, `<rss><channel><title>%s</title><image><url>%s/%[1]s.png</url></image><item/></channel></rss>`, name, feeds.URL)
		case "/good.png":
			w.Write(art.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(feeds.Close)
	return Handler(library.New(feeds.URL+listPath), fstest.MapFS{
		"index.html":      {Data: []byte("<title>Typod</title>")},
		"assets/index.js": {Data: []byte("1")},
	})
}

// artworkPaths returns the addresses of the good and bad feeds' artwork.
func artworkPaths(t *testing.T, site http.Handler) (good, bad string) {
	var episodes []struct{ FeedTitle, ArtworkSrc string }
	if err := json.NewDecoder(get(site, "/data/episodes.json").Body).Decode(&episodes); err != nil {
		t.Fatal(err)
	}
	for _, ep := range episodes {
		if ep.FeedTitle == "good" {
			good = "/" + ep.ArtworkSrc
		} else {
			bad = "/" + ep.ArtworkSrc
		}
	}
	return good, bad
}

func get(h http.Handler, path string, header ...string) *http.Response {
	r := httptest.NewRequest("GET", path, nil)
	if len(header) == 2 {
		r.Header.Set(header[0], header[1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Result()
}

func TestHandler(t *testing.T) {
	site := newSite(t, "/list")
	good, bad := artworkPaths(t, site)
	for _, tt := range []struct {
		path, contentType, cache string
		status                   int
	}{
		{"/", "text/html", revalidate, 200},
		{"/assets/index.js", "text/javascript", cacheForever, 200},
		{"/assets/missing.js", "text/plain", "", 404},
		{"/healthz", "text/plain", "", 200},
		{"/data/episodes.json", "application/json", "public, max-age=0, s-maxage=", 200},
		{good, "image/webp", cacheArtwork, 200},
		{strings.Replace(good, "-96", "-48", 1), "image/webp", cacheArtwork, 200},
		{bad, "text/html", cacheBriefly, 302},
		{strings.Replace(good, "-96", "-97", 1), "text/plain", "", 404},
		{"/data/artwork/other-96.webp", "text/plain", "", 404},
	} {
		res := get(site, tt.path)
		cache := res.Header.Get("Cache-Control")
		if res.StatusCode != tt.status ||
			!strings.HasPrefix(res.Header.Get("Content-Type"), tt.contentType) ||
			!strings.HasPrefix(cache, tt.cache) || (tt.cache == "" && cache != "") {
			t.Errorf("%s: %d %v", tt.path, res.StatusCode, res.Header)
		}
	}
	if loc := get(site, bad).Header.Get("Location"); !strings.HasSuffix(loc, "/bad.png") {
		t.Errorf("artwork that can't be converted redirects to %q", loc)
	}

	etag := get(site, "/data/episodes.json").Header.Get("ETag")
	if res := get(site, "/data/episodes.json", "If-None-Match", etag); res.StatusCode != http.StatusNotModified {
		t.Errorf("unchanged episodes: %d", res.StatusCode)
	}
}

func TestFeedsUnavailable(t *testing.T) {
	site := newSite(t, "/missing")
	for _, path := range []string{"/data/episodes.json", "/data/artwork/good-96.webp"} {
		res := get(site, path)
		if res.StatusCode != http.StatusBadGateway || res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %v", path, res.StatusCode, res.Header)
		}
	}
	if res := get(site, "/"); res.StatusCode != http.StatusOK {
		t.Errorf("/: %d", res.StatusCode)
	}
}
