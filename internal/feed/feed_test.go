package feed

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func parse(t *testing.T, xml string) *Feed {
	t.Helper()
	f, err := Parse(strings.NewReader(xml), now)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return f
}

// channel wraps the contents of a <channel> in the rest of a feed.
func channel(body string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd" xmlns:atom="http://www.w3.org/2005/Atom">
<channel>` + body + `</channel></rss>`
}

func TestParse(t *testing.T) {
	f := parse(t, channel(`
		<title>My Test Podcast</title>
		<image><url>https://example.com/art.jpg</url></image>
		<item>
			<guid>ep-1</guid>
			<title>Episode One</title>
			<link>https://example.com/1?a=1&amp;b=2</link>
			<pubDate>Mon, 03 Feb 2025 14:00:00 GMT</pubDate>
			<itunes:duration>01:15:30</itunes:duration>
			<enclosure url="https://example.com/ep1.mp3" type="audio/mpeg" />
			<description><![CDATA[<p>First & foremost.</p>]]></description>
		</item>
		<item><guid>ep-2</guid></item>`))

	if f.Title != "My Test Podcast" || f.ImageURL != "https://example.com/art.jpg" || len(f.Episodes) != 2 {
		t.Fatalf("got %+v", f)
	}
	got := f.Episodes[0]
	if got.Duration == nil || *got.Duration != 4530 {
		t.Errorf("duration = %v, want 4530", got.Duration)
	}
	got.Duration = nil
	want := Item{
		GUID:         "ep-1",
		Title:        "Episode One",
		Link:         "https://example.com/1?a=1&b=2",
		PubDate:      time.Date(2025, 2, 3, 14, 0, 0, 0, time.UTC),
		EnclosureURL: "https://example.com/ep1.mp3",
		Description:  "<p>First & foremost.</p>",
	}
	if got != want {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}

	bare := f.Episodes[1]
	if bare.Title != "Untitled" || bare.Duration != nil || !bare.PubDate.Equal(now) {
		t.Errorf("episode with only a guid = %+v", bare)
	}
}

func TestParseKeepsNamespacesApart(t *testing.T) {
	f := parse(t, channel(`
		<itunes:title>Wrong</itunes:title>
		<title>Right</title>
		<itunes:image href="https://example.com/itunes.jpg"/>
		<item>
			<itunes:title>Wrong</itunes:title>
			<title>Right</title>
			<atom:link href="https://example.com/wrong"/>
			<link>https://example.com/right</link>
			<itunes:summary>Summary</itunes:summary>
		</item>`))
	ep := f.Episodes[0]
	if f.Title != "Right" || ep.Title != "Right" || ep.Link != "https://example.com/right" {
		t.Errorf("got %+v", f)
	}
	if f.ImageURL != "https://example.com/itunes.jpg" {
		t.Errorf("ImageURL = %q", f.ImageURL)
	}
	if ep.Description != "Summary" {
		t.Errorf("Description = %q", ep.Description)
	}
}

func TestParseLimitsEpisodes(t *testing.T) {
	var items strings.Builder
	for i := range 15 {
		fmt.Fprintf(&items, "<item><guid>ep-%d</guid></item>", i)
	}
	// The title comes last to check that the channel is still read to the end.
	f := parse(t, channel(items.String()+"<title>Big Feed</title>"))
	if len(f.Episodes) != 10 || f.Episodes[9].GUID != "ep-9" || f.Title != "Big Feed" {
		t.Errorf("title %q, %d episodes", f.Title, len(f.Episodes))
	}
}

func TestParseGUIDFallback(t *testing.T) {
	tests := []struct{ item, want string }{
		{`<guid isPermaLink="false">id</guid><link>https://x.test/l</link>`, "id"},
		{`<guid></guid><link>https://x.test/l</link><enclosure url="https://x.test/e.mp3"/>`, "https://x.test/l"},
		{`<title>T</title><enclosure url="https://x.test/e.mp3"/>`, "https://x.test/e.mp3"},
		{`<title>T</title><pubDate>Mon, 03 Feb 2025 14:00:00 GMT</pubDate>`, "T|Mon, 03 Feb 2025 14:00:00 GMT"},
	}
	for _, tt := range tests {
		f := parse(t, channel("<item>"+tt.item+"</item>"))
		if got := f.Episodes[0].GUID; got != tt.want {
			t.Errorf("%s: GUID = %q, want %q", tt.item, got, tt.want)
		}
	}
}

func TestParseBrokenFeeds(t *testing.T) {
	for _, xml := range []string{
		"",
		"this is not xml at all <<<>>>",
		`<?xml version="1.0"?><html><body>Not a feed</body></html>`,
		`<rss version="2.0"><channel><title>Cut o`,
	} {
		if f, err := Parse(strings.NewReader(xml), now); err == nil {
			t.Errorf("Parse(%q) = %+v, want an error", xml, f)
		}
	}

	f := parse(t, `<rss><channel><title>AT&T &nbsp;Show</title><item><guid>1</guid></item><item><guid>2</gu`)
	if len(f.Episodes) != 1 || !strings.HasPrefix(f.Title, "AT&T") {
		t.Errorf("feed that is cut off = %+v", f)
	}

	f = parse(t, "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?><rss><channel><title>Caf\xe9</title></channel></rss>")
	if f.Title != "Café" {
		t.Errorf("Latin-1 title = %q", f.Title)
	}
}

func TestParseDuration(t *testing.T) {
	tests := map[string]int{ // -1 means unreadable
		"01:15:30": 4530, "45:00": 2700, "90": 90, "90.6": 91,
		"": -1, "abc": -1, "1:xx": -1, "1:2:3:4": -1, "-5": -1, "NaN": -1,
	}
	for in, want := range tests {
		got := -1
		if d := parseDuration(in); d != nil {
			got = *d
		}
		if got != want {
			t.Errorf("parseDuration(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParseDate(t *testing.T) {
	const want = "2025-02-03T14:00:00Z"
	for _, in := range []string{
		"Mon, 03 Feb 2025 14:00:00 GMT",
		"Mon, 3 Feb 2025 14:00:00 +0000",
		"Mon, 03 Feb 2025 09:00:00 EST",
		"Mon, 03 Feb 2025 07:00:00 -0700",
		"Monday, 03 February 2025 14:00:00 GMT",
		"03 Feb 2025 14:00 UT",
		"2025-02-03T14:00:00Z",
		"2025-02-03T09:00:00-05:00",
		"2025-02-03 14:00:00",
	} {
		got, ok := parseDate(in)
		if !ok || got.Format(time.RFC3339) != want {
			t.Errorf("parseDate(%q) = %v, %v; want %s", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "yesterday"} {
		if got, ok := parseDate(in); ok {
			t.Errorf("parseDate(%q) = %v, want no date", in, got)
		}
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Tech Talks Daily":     "tech-talks-daily",
		"  --Hello World--  ":  "hello-world",
		"It's a Test! Really?": "it-s-a-test-really",
		"Café Podcast":         "caf-podcast",
		"日本語":                  "",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMerge(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2025, 2, d, 10, 0, 0, 0, time.UTC) }
	got := Merge([]Source{
		{Feed: &Feed{Title: "Zebra", Episodes: []Item{{GUID: "z1", PubDate: day(1)}, {GUID: "z3", PubDate: day(3)}}}, Slug: "zebra"},
		{Feed: &Feed{Title: "alpha", Episodes: []Item{{GUID: "a2", PubDate: day(2)}, {GUID: "a1", PubDate: day(1)}}}, Slug: "alpha"},
	})
	var order []string
	for _, ep := range got {
		order = append(order, ep.GUID)
	}
	if s := strings.Join(order, " "); s != "z3 a2 a1 z1" {
		t.Errorf("order = %s, want z3 a2 a1 z1", s)
	}
}

// The frontend depends on these names and formats.
func TestEpisodeJSON(t *testing.T) {
	seconds := 60
	episodes := Merge([]Source{{
		Feed: &Feed{Title: "My Show", Episodes: []Item{{
			GUID: "e1", Title: "Ep", PubDate: now, Duration: &seconds,
			EnclosureURL: "https://example.com/e1.mp3", Description: "desc",
		}}},
		Slug: "my-show", ArtworkSrc: "data/artwork/my-show-96.webp",
	}})
	got, err := json.Marshal(episodes)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"guid":"e1","title":"Ep","link":null,"feedTitle":"My Show","feedSlug":"my-show",` +
		`"artworkSrc":"data/artwork/my-show-96.webp","pubDate":"2026-01-02T03:04:05.000Z","duration":60,` +
		`"enclosureUrl":"https://example.com/e1.mp3","description":"desc"}]`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
