// Package gomod is the library behind the gomod command line:
// the HTTP client, request shaping, and typed data models for the Go Module
// Proxy (proxy.golang.org).
//
// The Client sets a real User-Agent, paces requests to 200 ms by default, and
// retries 429/5xx responses with exponential backoff.
package gomod

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultUserAgent identifies the client to proxy.golang.org.
const DefaultUserAgent = "gomod/dev (+https://github.com/tamnd/gomod-cli)"

// Host is the proxy hostname; the URI driver in domain.go claims it.
const Host = "proxy.golang.org"

// DefaultBaseURL is the root every request is built from.
const DefaultBaseURL = "https://" + Host

// ErrNotFound is returned when the proxy returns 404 for a module or version.
var ErrNotFound = fmt.Errorf("not found")

// ModuleInfo is returned by the latest and info commands.
type ModuleInfo struct {
	Module  string `json:"module"`
	Version string `json:"version"`
	Time    string `json:"time,omitempty"`
}

// ModContent is returned by the mod command: the raw go.mod text.
type ModContent struct {
	Module  string `json:"module"`
	Version string `json:"version"`
	Content string `json:"content"`
}

// Config holds constructor parameters.
type Config struct {
	BaseURL   string
	UserAgent string
	Rate      time.Duration
	Retries   int
	Timeout   time.Duration
}

// DefaultConfig returns sensible defaults.
func DefaultConfig() Config {
	return Config{
		BaseURL:   DefaultBaseURL,
		UserAgent: DefaultUserAgent,
		Rate:      200 * time.Millisecond,
		Retries:   3,
		Timeout:   30 * time.Second,
	}
}

// Client talks to proxy.golang.org over HTTP.
type Client struct {
	baseURL   string
	HTTP      *http.Client
	UserAgent string
	// Rate is the minimum gap between requests. Zero means no pacing.
	Rate    time.Duration
	Retries int
	last    time.Time
}

// NewClient returns a Client with sensible defaults.
func NewClient() *Client {
	cfg := DefaultConfig()
	return &Client{
		baseURL:   cfg.BaseURL,
		HTTP:      &http.Client{Timeout: cfg.Timeout},
		UserAgent: cfg.UserAgent,
		Rate:      cfg.Rate,
		Retries:   cfg.Retries,
	}
}

// Latest returns the latest version info for the given module path.
func (c *Client) Latest(ctx context.Context, module string) (*ModuleInfo, error) {
	rawURL := c.baseURL + "/" + encodeModule(module) + "/@latest"
	var wire struct {
		Version string `json:"Version"`
		Time    string `json:"Time"`
	}
	if err := c.getJSON(ctx, rawURL, &wire); err != nil {
		return nil, fmt.Errorf("latest %s: %w", module, err)
	}
	return &ModuleInfo{Module: module, Version: wire.Version, Time: wire.Time}, nil
}

// Versions returns all known versions for the given module path.
func (c *Client) Versions(ctx context.Context, module string) ([]string, error) {
	rawURL := c.baseURL + "/" + encodeModule(module) + "/@v/list"
	body, err := c.Get(ctx, rawURL)
	if err != nil {
		return nil, fmt.Errorf("versions %s: %w", module, err)
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		return []string{}, nil
	}
	lines := strings.Split(text, "\n")
	var out []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l != "" {
			out = append(out, l)
		}
	}
	return out, nil
}

// Info returns version info for a specific version of a module.
func (c *Client) Info(ctx context.Context, module, version string) (*ModuleInfo, error) {
	rawURL := c.baseURL + "/" + encodeModule(module) + "/@v/" + version + ".info"
	var wire struct {
		Version string `json:"Version"`
		Time    string `json:"Time"`
	}
	if err := c.getJSON(ctx, rawURL, &wire); err != nil {
		return nil, fmt.Errorf("info %s@%s: %w", module, version, err)
	}
	return &ModuleInfo{Module: module, Version: wire.Version, Time: wire.Time}, nil
}

// Mod returns the go.mod content for a specific version of a module.
func (c *Client) Mod(ctx context.Context, module, version string) (*ModContent, error) {
	rawURL := c.baseURL + "/" + encodeModule(module) + "/@v/" + version + ".mod"
	body, err := c.Get(ctx, rawURL)
	if err != nil {
		return nil, fmt.Errorf("mod %s@%s: %w", module, version, err)
	}
	return &ModContent{Module: module, Version: version, Content: string(body)}, nil
}

// encodeModule applies the Go module proxy encoding: each uppercase letter U is
// replaced with !u (the lowercase form). E.g. BurntSushi → !burnt!sushi.
func encodeModule(path string) string {
	var b strings.Builder
	for _, r := range path {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('!')
			b.WriteRune(r + 32) // to lower
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ─── HTTP ────────────────────────────────────────────────────────────────────

// Get fetches rawURL and returns the body bytes. It paces and retries.
func (c *Client) Get(ctx context.Context, rawURL string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, rawURL)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", rawURL, lastErr)
}

func (c *Client) do(ctx context.Context, rawURL string) ([]byte, bool, error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return nil, false, ErrNotFound
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	if c.Rate <= 0 {
		return
	}
	if wait := c.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func (c *Client) getJSON(ctx context.Context, rawURL string, v any) error {
	body, err := c.Get(ctx, rawURL)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("decode %s: %w", rawURL, err)
	}
	return nil
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}
