package gomod

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestClient(srv *httptest.Server) *Client {
	c := NewClient()
	c.baseURL = srv.URL
	c.Rate = 0
	return c
}

func TestGetSendsUserAgent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("request carried no User-Agent")
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "ok" {
		t.Errorf("body = %q, want ok", body)
	}
}

func TestGetRetriesOn503(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("recovered"))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	c.Retries = 5

	start := time.Now()
	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "recovered" {
		t.Errorf("body = %q after retries", body)
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Error("retries did not back off")
	}
}

func TestLatest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/@latest") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"Version":"v1.12.0","Time":"2026-02-28T10:10:09Z"}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	info, err := c.Latest(context.Background(), "github.com/gin-gonic/gin")
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != "v1.12.0" {
		t.Errorf("Version = %q, want v1.12.0", info.Version)
	}
	if info.Module != "github.com/gin-gonic/gin" {
		t.Errorf("Module = %q, want github.com/gin-gonic/gin", info.Module)
	}
	if info.Time != "2026-02-28T10:10:09Z" {
		t.Errorf("Time = %q, want 2026-02-28T10:10:09Z", info.Time)
	}
}

func TestVersions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/@v/list") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("v1.0.0\nv1.1.0\nv1.2.0\n"))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	versions, err := c.Versions(context.Background(), "github.com/gin-gonic/gin")
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 3 {
		t.Fatalf("got %d versions, want 3", len(versions))
	}
	if versions[0] != "v1.0.0" {
		t.Errorf("versions[0] = %q, want v1.0.0", versions[0])
	}
}

func TestInfo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1.9.0.info") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"Version":"v1.9.0","Time":"2023-06-01T00:00:00Z"}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	info, err := c.Info(context.Background(), "github.com/gin-gonic/gin", "v1.9.0")
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != "v1.9.0" {
		t.Errorf("Version = %q, want v1.9.0", info.Version)
	}
}

func TestMod(t *testing.T) {
	const modContent = "module github.com/gin-gonic/gin\n\ngo 1.18\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1.9.0.mod") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(modContent))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	mc, err := c.Mod(context.Background(), "github.com/gin-gonic/gin", "v1.9.0")
	if err != nil {
		t.Fatal(err)
	}
	if mc.Content != modContent {
		t.Errorf("Content = %q, want %q", mc.Content, modContent)
	}
	if mc.Module != "github.com/gin-gonic/gin" {
		t.Errorf("Module = %q", mc.Module)
	}
}

func TestEncodeModule(t *testing.T) {
	cases := []struct{ in, want string }{
		{"github.com/gin-gonic/gin", "github.com/gin-gonic/gin"},
		{"github.com/BurntSushi/toml", "github.com/!burnt!sushi/toml"},
		{"github.com/Azure/azure-sdk-for-go", "github.com/!azure/azure-sdk-for-go"},
	}
	for _, tc := range cases {
		got := encodeModule(tc.in)
		if got != tc.want {
			t.Errorf("encodeModule(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestGet404(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	_, err := c.Get(context.Background(), srv.URL+"/missing")
	if err == nil {
		t.Fatal("expected error for 404, got nil")
	}
}
