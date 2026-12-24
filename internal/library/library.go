// Package library holds the podcast data that Typod serves, and refreshes it
// when it is out of date.
//
// There is no scheduler. Data expires at 5 PM Eastern every day, and the first
// request after that fetches the feeds again. This suits hosts such as Vercel,
// where the server isn't running between requests and keeps nothing on disk.
package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"
	_ "time/tzdata" // the host may not have time zone data

	"golang.org/x/sync/errgroup"

	"github.com/pglevy/typod/internal/artwork"
	"github.com/pglevy/typod/internal/feed"
)

const (
	refreshHour    = 17 // 5 PM Eastern
	refreshTimeout = 30 * time.Second
	retryAfter     = 15 * time.Minute // when a feed couldn't be fetched
	maxFetches     = 8
	maxEncodes     = 2 // decoding full-size artwork takes a lot of memory
)

var eastern = mustLoadLocation("America/New_York")

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// nextRefresh returns the first 5 PM Eastern after t.
func nextRefresh(t time.Time) time.Time {
	t = t.In(eastern)
	next := time.Date(t.Year(), t.Month(), t.Day(), refreshHour, 0, 0, 0, eastern)
	if !next.After(t) {
		next = time.Date(t.Year(), t.Month(), t.Day()+1, refreshHour, 0, 0, 0, eastern)
	}
	return next
}

// Snapshot is the result of one refresh. It is never modified.
type Snapshot struct {
	Episodes []byte    // the contents of episodes.json
	Updated  time.Time // when the feeds were fetched
	Expires  time.Time // when to fetch them again

	artwork map[string]string // feed ID to original image URL
}

// Library fetches the feeds named in a list and keeps the latest result.
type Library struct {
	listURL string
	now     func() time.Time

	mu      sync.Mutex // held during a refresh, so that only one runs at a time
	current *Snapshot
	feeds   map[string]*feed.Feed // the last good copy of each feed, by URL

	thumbsMu sync.Mutex
	thumbs   map[thumbKey][]byte
	encodes  chan struct{}
}

type thumbKey struct {
	url  string
	size int
}

// New returns a library for the feed list at listURL.
func New(listURL string) *Library {
	return &Library{
		listURL: listURL,
		now:     time.Now,
		feeds:   map[string]*feed.Feed{},
		thumbs:  map[thumbKey][]byte{},
		encodes: make(chan struct{}, maxEncodes),
	}
}

// Current returns the podcast data, fetching the feeds first if there is none
// yet or it has expired. If that fails, it returns the previous data.
func (l *Library) Current() (*Snapshot, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.current != nil && l.now().Before(l.current.Expires) {
		return l.current, nil
	}

	// This isn't tied to the request that triggered it, because other requests
	// may be waiting for the result too.
	ctx, cancel := context.WithTimeout(context.Background(), refreshTimeout)
	defer cancel()
	next, err := l.refresh(ctx)
	if err != nil {
		slog.Error("refresh failed", "err", err)
		if l.current == nil {
			return nil, err
		}
		old := *l.current
		old.Expires = l.now().Add(retryAfter)
		next = &old
	}
	l.current = next
	return next, nil
}

// refresh fetches everything. The caller must hold l.mu.
func (l *Library) refresh(ctx context.Context) (*Snapshot, error) {
	start := l.now()
	urls, err := feed.FetchList(ctx, l.listURL)
	if err != nil {
		return nil, fmt.Errorf("fetching the feed list: %w", err)
	}

	fetched := make([]*feed.Feed, len(urls))
	var g errgroup.Group
	g.SetLimit(maxFetches)
	for i, url := range urls {
		g.Go(func() error {
			f, err := feed.Fetch(ctx, url)
			if err != nil {
				slog.Warn("skipping feed", "err", err)
				return nil
			}
			fetched[i] = f
			return nil
		})
	}
	g.Wait()

	next := &Snapshot{Updated: start, Expires: nextRefresh(start), artwork: map[string]string{}}
	feeds := map[string]*feed.Feed{}
	var sources []feed.Source
	for i, url := range urls {
		f := fetched[i]
		if f == nil {
			if retry := start.Add(retryAfter); retry.Before(next.Expires) {
				next.Expires = retry
			}
			if f = l.feeds[url]; f == nil {
				continue
			}
		}
		feeds[url] = f

		source := feed.Source{Feed: f, Slug: feed.Slug(f.Title)}
		if f.ImageURL != "" {
			id := feedID(url)
			next.artwork[id] = f.ImageURL
			source.ArtworkSrc = "data/artwork/" + id + "-96.webp"
		}
		sources = append(sources, source)
	}
	if len(sources) == 0 {
		return nil, errors.New("none of the feeds could be fetched")
	}

	episodes := feed.Merge(sources)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(episodes); err != nil {
		return nil, err
	}
	next.Episodes = buf.Bytes()
	l.feeds = feeds
	l.dropUnusedThumbs(next)

	slog.Info("refreshed", "feeds", len(sources), "of", len(urls), "episodes", len(episodes),
		"took", l.now().Sub(start).Round(time.Millisecond), "expires", next.Expires)
	return next, nil
}

// feedID returns a short name for a feed that is safe to use in a URL.
func feedID(feedURL string) string {
	sum := sha256.Sum256([]byte(feedURL))
	return hex.EncodeToString(sum[:6])
}

// ErrNoArtwork means that there is no such feed, or that it has no artwork.
var ErrNoArtwork = errors.New("no such artwork")

// ImageURL returns the address of the full-size artwork of the feed with the
// given ID. If the feeds haven't been fetched yet it fetches only that one,
// because a host may start a new server for every image on the page.
func (l *Library) ImageURL(ctx context.Context, id string) (string, error) {
	l.mu.Lock()
	current := l.current
	l.mu.Unlock()
	if current != nil {
		if url := current.artwork[id]; url != "" {
			return url, nil
		}
	}

	urls, err := feed.FetchList(ctx, l.listURL)
	if err != nil {
		return "", fmt.Errorf("fetching the feed list: %w", err)
	}
	i := slices.IndexFunc(urls, func(url string) bool { return feedID(url) == id })
	if i < 0 {
		return "", ErrNoArtwork
	}
	f, err := feed.Fetch(ctx, urls[i])
	if err != nil {
		return "", err
	}
	if f.ImageURL == "" {
		return "", ErrNoArtwork
	}
	return f.ImageURL, nil
}

// Thumbnail returns the image at url as a WebP of size x size pixels.
func (l *Library) Thumbnail(ctx context.Context, url string, size int) ([]byte, error) {
	key := thumbKey{url, size}
	l.thumbsMu.Lock()
	thumb, ok := l.thumbs[key]
	l.thumbsMu.Unlock()
	if ok {
		return thumb, nil
	}

	original, err := feed.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	l.encodes <- struct{}{}
	defer func() { <-l.encodes }()
	thumb, err = artwork.Thumbnail(original, size)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}

	l.thumbsMu.Lock()
	l.thumbs[key] = thumb
	l.thumbsMu.Unlock()
	return thumb, nil
}

func (l *Library) dropUnusedThumbs(s *Snapshot) {
	used := map[string]bool{}
	for _, url := range s.artwork {
		used[url] = true
	}
	l.thumbsMu.Lock()
	defer l.thumbsMu.Unlock()
	for key := range l.thumbs {
		if !used[key.url] {
			delete(l.thumbs, key)
		}
	}
}
