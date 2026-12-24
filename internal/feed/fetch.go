package feed

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	userAgent = "Typod/1.0 (podcast-player)"
	timeout   = 15 * time.Second
	maxBody   = 50 << 20
)

// Get downloads a URL, giving up after 15 seconds.
func Get(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("%s: larger than %d bytes", url, maxBody)
	}
	return body, nil
}

// FetchList downloads the list of feed URLs, which has one URL per line. Other
// lines are ignored.
func FetchList(ctx context.Context, url string) ([]string, error) {
	body, err := Get(ctx, url)
	if err != nil {
		return nil, err
	}
	var urls []string
	for line := range strings.Lines(string(body)) {
		line = strings.TrimSpace(line)
		isURL := strings.HasPrefix(line, "http://") || strings.HasPrefix(line, "https://")
		if isURL && !slices.Contains(urls, line) {
			urls = append(urls, line)
		}
	}
	if len(urls) == 0 {
		return nil, errors.New("the feed list has no URLs in it")
	}
	return urls, nil
}

// Fetch downloads and parses one feed.
func Fetch(ctx context.Context, url string) (*Feed, error) {
	body, err := Get(ctx, url)
	if err != nil {
		return nil, err
	}
	body = bytes.TrimPrefix(body, []byte("\ufeff"))
	f, err := Parse(bytes.NewReader(body), time.Now())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	return f, nil
}
