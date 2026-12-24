package feed

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html/charset"
)

// node is any XML element. Feeds reuse names across namespaces (<title> and
// <itunes:title>, <link> and <atom:link>), and a struct tag such as xml:"title"
// matches all of them, so elements are picked by namespace and name instead.
type node struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Text     string     `xml:",chardata"`
	Children []node     `xml:",any"`
}

func (n node) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return strings.TrimSpace(a.Value)
		}
	}
	return ""
}

// is reports whether the element has the given name, which is either a plain
// RSS name or one starting with "itunes:".
func (n node) is(name string) bool {
	itunes := strings.HasPrefix(name, "itunes:")
	if n.XMLName.Local != strings.TrimPrefix(name, "itunes:") {
		return false
	}
	// The namespace is the bare prefix if the feed forgot to declare it.
	space := strings.ToLower(n.XMLName.Space)
	if itunes {
		return space == "itunes" || strings.Contains(space, "itunes.com")
	}
	return space == ""
}

func (n node) child(name string) node {
	for _, c := range n.Children {
		if c.is(name) {
			return c
		}
	}
	return node{}
}

// text returns the text of the first child with one of the names that has any.
func (n node) text(names ...string) string {
	for _, name := range names {
		for _, c := range n.Children {
			if s := strings.TrimSpace(c.Text); s != "" && c.is(name) {
				return s
			}
		}
	}
	return ""
}

var errNoChannel = errors.New("no <rss><channel> element")

// Parse reads an RSS feed, keeping its first 10 episodes. Episodes without a
// usable date are given now as their date.
func Parse(r io.Reader, now time.Time) (*Feed, error) {
	d := xml.NewDecoder(r)
	d.Strict = false // real feeds contain stray & and HTML entities
	d.Entity = xml.HTMLEntity
	d.CharsetReader = charset.NewReaderLabel

	if err := enterChannel(d); err != nil {
		return nil, err
	}

	var channel node
	var items []Item
	for {
		tok, err := d.Token()
		if err != nil {
			// Keep what was read if the feed is broken further down.
			if len(items) > 0 {
				break
			}
			return nil, fmt.Errorf("reading channel: %w", err)
		}
		if _, ok := tok.(xml.EndElement); ok {
			break // </channel>: child elements are consumed whole below
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}

		isItem := node{XMLName: start.Name}.is("item")
		if isItem && len(items) == maxEpisodes {
			err = d.Skip()
		} else {
			var n node
			if err = d.DecodeElement(&n, &start); err == nil {
				if isItem {
					items = append(items, parseItem(n, now))
				} else {
					channel.Children = append(channel.Children, n)
				}
			}
		}
		if err != nil && len(items) == 0 {
			return nil, fmt.Errorf("reading <%s>: %w", start.Name.Local, err)
		}
		if err != nil {
			break
		}
	}

	feed := &Feed{
		Title:    channel.text("title"),
		ImageURL: channel.child("image").text("url"),
		Episodes: items,
	}
	if feed.Title == "" {
		feed.Title = "Untitled"
	}
	if feed.ImageURL == "" {
		feed.ImageURL = channel.child("itunes:image").attr("href")
	}
	return feed, nil
}

// enterChannel advances the decoder to just inside <rss><channel>.
func enterChannel(d *xml.Decoder) error {
	inRSS := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return errNoChannel
		}
		if err != nil {
			return err
		}
		start, ok := tok.(xml.StartElement)
		switch {
		case !ok:
		case !inRSS && start.Name.Local != "rss":
			return errNoChannel
		case !inRSS:
			inRSS = true
		case start.Name.Local == "channel":
			return nil
		default:
			if err := d.Skip(); err != nil {
				return err
			}
		}
	}
}

func parseItem(n node, now time.Time) Item {
	item := Item{
		Title:        n.text("title"),
		Link:         n.text("link"),
		Duration:     parseDuration(n.text("itunes:duration")),
		EnclosureURL: n.child("enclosure").attr("url"),
		Description:  n.text("description", "itunes:summary"),
	}
	if item.Title == "" {
		item.Title = "Untitled"
	}

	rawDate := n.text("pubDate")
	date, ok := parseDate(rawDate)
	item.PubDate = date
	if !ok {
		item.PubDate = now
	}

	// The browser finds the episode it was playing by GUID, so it has to be
	// unique and has to be the same every time the feed is read.
	for _, guid := range []string{n.text("guid"), item.Link, item.EnclosureURL, item.Title + "|" + rawDate} {
		if guid != "" {
			item.GUID = guid
			break
		}
	}
	return item
}

// parseDuration reads HH:MM:SS, MM:SS or a number of seconds.
func parseDuration(s string) *int {
	parts := strings.Split(s, ":")
	if len(parts) > 3 {
		return nil
	}
	var total float64
	for _, p := range parts {
		n, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || n < 0 || n > 1e6 || math.IsNaN(n) {
			return nil
		}
		total = total*60 + n
	}
	seconds := int(math.Round(total))
	return &seconds
}

// zones are the named time zones RFC 822 allows. time.Parse accepts names like
// these but, unless they are local, reads them as UTC.
var zones = map[string]string{
	"UT": "+0000", "UTC": "+0000", "GMT": "+0000", "Z": "+0000",
	"EST": "-0500", "EDT": "-0400",
	"CST": "-0600", "CDT": "-0500",
	"MST": "-0700", "MDT": "-0600",
	"PST": "-0800", "PDT": "-0700",
}

var dateLayouts = []string{
	"2 Jan 2006 15:04:05 -0700",
	"2 Jan 2006 15:04 -0700",
	"2 Jan 2006 15:04:05 -07:00",
	"2 January 2006 15:04:05 -0700",
	"2 Jan 06 15:04:05 -0700",
	"2 Jan 2006 15:04:05",
	"2 Jan 2006",
	time.RFC3339,
	"2006-01-02T15:04:05-0700",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05 -0700",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

// parseDate reads the date formats found in feeds. Dates without a time zone are
// taken as UTC.
func parseDate(s string) (time.Time, bool) {
	// The weekday adds nothing, and feeds spell it in several ways.
	if _, rest, ok := strings.Cut(s, ","); ok {
		s = rest
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return time.Time{}, false
	}
	last := &fields[len(fields)-1]
	if offset, ok := zones[strings.ToUpper(*last)]; ok {
		*last = offset
	}
	s = strings.Join(fields, " ")
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}
