package library

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNextRefresh(t *testing.T) {
	for _, tt := range []struct{ now, want string }{
		{"2026-01-15T12:00:00-05:00", "2026-01-15T17:00:00-05:00"},
		{"2026-01-15T17:00:00-05:00", "2026-01-16T17:00:00-05:00"},
		{"2026-01-15T23:00:00-05:00", "2026-01-16T17:00:00-05:00"},
		{"2026-01-16T01:00:00Z", "2026-01-16T17:00:00-05:00"},      // still the 15th in New York
		{"2026-03-07T18:00:00-05:00", "2026-03-08T17:00:00-04:00"}, // clocks go forward
		{"2026-10-31T18:00:00-04:00", "2026-11-01T17:00:00-05:00"}, // clocks go back
	} {
		now, _ := time.Parse(time.RFC3339, tt.now)
		if got := nextRefresh(now).Format(time.RFC3339); got != tt.want {
			t.Errorf("nextRefresh(%s) = %s, want %s", tt.now, got, tt.want)
		}
	}
}

// host serves a feed list and feeds a and b, any of which can be broken.
type host struct {
	*httptest.Server
	broken    sync.Map // path to true
	listReads atomic.Int32
	aReads    atomic.Int32
	bReads    atomic.Int32
}

func (h *host) feedReads(path string) int32 {
	if path == "/a" {
		return h.aReads.Load()
	}
	return h.bReads.Load()
}

func newHost(t *testing.T) *host {
	h := &host{}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			h.listReads.Add(1)
		case "/a":
			h.aReads.Add(1)
		case "/b":
			h.bReads.Add(1)
		}
		if _, ok := h.broken.Load(r.URL.Path); ok {
			http.Error(w, "broken", http.StatusInternalServerError)
			return
		}
		if r.URL.Path == "/list" {
			fmt.Fprintf(w, "# my feeds\n%[1]s/a\n\n%[1]s/b\r\n%[1]s/a\n", h.URL)
			return
		}
		fmt.Fprintf(w, `<rss><channel><title>Show</title><image><url>%s/art%s</url></image>
			<item><guid>guid%s</guid></item></channel></rss>`, h.URL, r.URL.Path, r.URL.Path)
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *host) library(now *time.Time) *Library {
	l := New(h.URL + "/list")
	l.now = func() time.Time { return *now }
	return l
}

func current(t *testing.T, l *Library) *Snapshot {
	t.Helper()
	s, err := l.Current()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func has(s *Snapshot, guid string) bool {
	return strings.Contains(string(s.Episodes), `"`+guid+`"`)
}

func TestCurrentRefreshesOnlyWhenExpired(t *testing.T) {
	h := newHost(t)
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, eastern)
	l := h.library(&now)

	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() { l.Current() })
	}
	wg.Wait()
	s := current(t, l)
	if n := h.listReads.Load(); n != 1 {
		t.Errorf("simultaneous requests caused %d refreshes, want 1", n)
	}
	if !has(s, "guid/a") || !has(s, "guid/b") || strings.Count(string(s.Episodes), "guid/a") != 1 {
		t.Errorf("episodes = %s", s.Episodes)
	}
	// Both feeds have the same title, but not the same artwork.
	for _, path := range []string{"/a", "/b"} {
		if got := s.artwork[feedID(h.URL+path)]; got != h.URL+"/art"+path {
			t.Errorf("artwork of %s = %q", path, got)
		}
	}

	now = time.Date(2026, 1, 15, 16, 59, 0, 0, eastern)
	current(t, l)
	if n := h.listReads.Load(); n != 1 {
		t.Errorf("refreshed before 5 PM")
	}
	now = time.Date(2026, 1, 15, 17, 0, 0, 0, eastern)
	current(t, l)
	if n := h.listReads.Load(); n != 2 {
		t.Errorf("did not refresh at 5 PM")
	}
}

func TestImageURLFetchesOnlyOneFeed(t *testing.T) {
	h := newHost(t)
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, eastern)
	l := h.library(&now)
	id := feedID(h.URL + "/b")

	got, err := l.ImageURL(t.Context(), id)
	if err != nil || got != h.URL+"/art/b" {
		t.Errorf("ImageURL = %q, %v", got, err)
	}
	if a, b := h.feedReads("/a"), h.feedReads("/b"); a != 0 || b != 1 {
		t.Errorf("fetched feed a %d times and feed b %d times, want 0 and 1", a, b)
	}

	// Once the feeds have been fetched, nothing more has to be.
	current(t, l)
	if _, err := l.ImageURL(t.Context(), id); err != nil {
		t.Error(err)
	}
	if n := h.feedReads("/b"); n != 2 {
		t.Errorf("fetched feed b %d times, want 2", n)
	}

	if _, err := l.ImageURL(t.Context(), "other"); !errors.Is(err, ErrNoArtwork) {
		t.Errorf("unknown feed: %v", err)
	}
}

func TestCurrentKeepsLastGoodData(t *testing.T) {
	h := newHost(t)
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, eastern)
	l := h.library(&now)
	current(t, l)

	// One feed breaks: its episodes stay, and it is retried soon.
	h.broken.Store("/a", true)
	now = now.AddDate(0, 0, 1)
	s := current(t, l)
	if !has(s, "guid/a") || !has(s, "guid/b") {
		t.Errorf("episodes = %s", s.Episodes)
	}
	if want := now.Add(retryAfter); !s.Expires.Equal(want) {
		t.Errorf("expires %v, want %v", s.Expires, want)
	}

	// Everything breaks.
	h.broken.Store("/list", true)
	now = now.AddDate(0, 0, 1)
	s = current(t, l)
	if !has(s, "guid/a") || !s.Expires.Equal(now.Add(retryAfter)) {
		t.Errorf("episodes = %s, expires %v", s.Episodes, s.Expires)
	}
}

func TestCurrentWithNothingToFallBackOn(t *testing.T) {
	h := newHost(t)
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, eastern)
	l := h.library(&now)

	h.broken.Store("/list", true)
	if _, err := l.Current(); err == nil {
		t.Error("want an error when the list is broken")
	}
	h.broken.Delete("/list")
	h.broken.Store("/a", true)
	if s := current(t, l); has(s, "guid/a") || !has(s, "guid/b") {
		t.Errorf("episodes = %s", s.Episodes)
	}
	h.broken.Store("/b", true)
	if _, err := h.library(&now).Current(); err == nil {
		t.Error("want an error when every feed is broken")
	}
}
