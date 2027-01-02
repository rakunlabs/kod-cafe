// Package releases knows the newest version of kod. The server asks GitHub for
// it, so that the browsers of people don't have to.
package releases

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	address   = "https://api.github.com/repos/rakunlabs/kod/releases/latest"
	files     = "https://github.com/rakunlabs/kod/releases/download/"
	timeout   = 10 * time.Second
	maxAnswer = 1 << 20
	// fresh is how long an answer is good, and again when to ask after a
	// mistake.
	fresh = time.Hour
	again = 5 * time.Minute
)

// File is one to download.
type File struct {
	// System is such as "linux-x86_64".
	System string `json:"system"`
	URL    string `json:"url"`
	Size   int64  `json:"size"`
}

// Release is a version of kod.
type Release struct {
	Version string `json:"version"`
	Date    string `json:"date"`
	Files   []File `json:"files"`
}

// Latest keeps the newest one.
type Latest struct {
	address string
	client  *http.Client

	mu     sync.Mutex
	known  *Release
	next   time.Time
	asking bool
}

// New returns one that has not asked yet.
func New() *Latest { return &Latest{address: address, client: &http.Client{Timeout: timeout}} }

// Get returns what is known, or nil. Nobody waits for GitHub: a new answer is
// there for the next one.
func (l *Latest) Get(ctx context.Context) *Release {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.asking && time.Now().After(l.next) {
		l.asking = true
		go l.look(context.WithoutCancel(ctx))
	}

	return l.known
}

func (l *Latest) look(ctx context.Context) {
	found, err := l.ask(ctx)

	l.mu.Lock()
	defer l.mu.Unlock()

	l.asking, l.next = false, time.Now().Add(fresh)
	if err != nil {
		slog.WarnContext(ctx, "look for the newest kod", "error", err)
		l.next = time.Now().Add(again)

		return
	}
	l.known = found
}

// ask returns nil if there is no release.
func (l *Latest) ask(ctx context.Context) (*Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.address, nil)
	if err != nil {
		return nil, fmt.Errorf("ask GitHub; %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "kod-cafe")

	resp, err := l.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ask GitHub; %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered with %d", resp.StatusCode)
	}

	var answer struct {
		Tag       string `json:"tag_name"`
		Published string `json:"published_at"`
		Assets    []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(&answer); err != nil {
		return nil, fmt.Errorf("read answer of GitHub; %w", err)
	}

	out := &Release{Version: strings.TrimPrefix(answer.Tag, "v"), Date: answer.Published, Files: []File{}}
	for _, asset := range answer.Assets {
		name, _, _ := strings.Cut(asset.Name, ".")
		system, ok := strings.CutPrefix(name, "kod-")
		// The page links to it, so it has to be one of ours.
		if ok && !strings.HasPrefix(system, "server-") && strings.HasPrefix(asset.URL, files) {
			out.Files = append(out.Files, File{System: system, URL: asset.URL, Size: asset.Size})
		}
	}

	return out, nil
}
