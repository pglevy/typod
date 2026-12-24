// Package feed fetches podcast RSS feeds and turns them into episodes.
package feed

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"
)

// maxEpisodes is how many episodes are kept from each feed.
const maxEpisodes = 10

// Feed is one parsed podcast feed.
type Feed struct {
	Title    string
	ImageURL string // empty if the feed has no artwork
	Episodes []Item
}

// Item is one episode as it appears in its feed.
type Item struct {
	GUID         string
	Title        string
	Link         string // empty if the item has no link
	PubDate      time.Time
	Duration     *int // seconds; nil if missing or unreadable
	EnclosureURL string
	Description  string
}

// Episode is one entry in episodes.json. The fields match the Episode type in
// src/types.ts.
type Episode struct {
	GUID         string  `json:"guid"`
	Title        string  `json:"title"`
	Link         *string `json:"link"`
	FeedTitle    string  `json:"feedTitle"`
	FeedSlug     string  `json:"feedSlug"`
	ArtworkSrc   *string `json:"artworkSrc"`
	PubDate      Date    `json:"pubDate"`
	Duration     *int    `json:"duration"`
	EnclosureURL string  `json:"enclosureUrl"`
	Description  string  `json:"description"`
}

// Date is a time that is written to JSON the way JavaScript's toISOString does.
type Date struct{ time.Time }

func (d Date) MarshalJSON() ([]byte, error) {
	return []byte(d.UTC().Format(`"2006-01-02T15:04:05.000Z"`)), nil
}

// Source is a feed along with the details its episodes are published with.
type Source struct {
	Feed       *Feed
	Slug       string
	ArtworkSrc string // empty if the feed has no artwork
}

// Merge combines the episodes of every source into one list, newest first.
// Episodes published at the same moment are ordered by feed title.
func Merge(sources []Source) []Episode {
	episodes := []Episode{} // not nil, so that no episodes is [] in JSON
	for _, s := range sources {
		for _, item := range s.Feed.Episodes {
			episodes = append(episodes, Episode{
				GUID:         item.GUID,
				Title:        item.Title,
				Link:         optional(item.Link),
				FeedTitle:    s.Feed.Title,
				FeedSlug:     s.Slug,
				ArtworkSrc:   optional(s.ArtworkSrc),
				PubDate:      Date{item.PubDate},
				Duration:     item.Duration,
				EnclosureURL: item.EnclosureURL,
				Description:  item.Description,
			})
		}
	}
	slices.SortStableFunc(episodes, func(a, b Episode) int {
		return cmp.Or(
			b.PubDate.Compare(a.PubDate.Time),
			strings.Compare(strings.ToLower(a.FeedTitle), strings.ToLower(b.FeedTitle)),
		)
	})
	return episodes
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slug turns a feed title into a name that is safe to use in a URL. It is empty
// if the title has no ASCII letters or digits.
func Slug(title string) string {
	return strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
}
