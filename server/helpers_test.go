package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Fixture markers and contents. Text fixtures are padded past minGzipSize so
// that gzip applies to them.
var (
	padding        = strings.Repeat("<!-- padding to make the file worth compressing -->\n", 10)
	indexHTML      = "<!doctype html><title>home</title><h1>INDEX-MARKER</h1>\n" + padding
	notFoundHTML   = "<!doctype html><title>404</title><h1>NOT-FOUND-MARKER</h1>\n" + padding
	serviceHTML    = "<!doctype html><title>x</title><h1>SERVICE-X-MARKER</h1>\n" + padding
	astroJS        = "console.log('ASTRO-JS-MARKER');\n" + strings.Repeat("// padding line for gzip\n", 20)
	faviconSVG     = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><title>FAVICON</title>` + strings.Repeat(`<rect width="1" height="1"/>`, 12) + "</svg>\n"
	secretContents = "TOP-SECRET-OUTSIDE-STATIC-DIR"
)

// newStaticDir creates a temporary STATIC_DIR containing index.html,
// 404.html, uslugi/x/index.html, _astro/a.js and favicon.svg (plus a few
// extra files for content-type tests). A secret file is placed next to it,
// outside the static root, to test path traversal.
func newStaticDir(t *testing.T) string {
	t.Helper()
	parent := t.TempDir()
	root := filepath.Join(parent, "dist")
	files := map[string]string{
		"index.html":          indexHTML,
		"404.html":            notFoundHTML,
		"uslugi/x/index.html": serviceHTML,
		"_astro/a.js":         astroJS,
		"favicon.svg":         faviconSVG,
		"assets/photo.avif":   strings.Repeat("A", 600),
		"assets/photo.webp":   strings.Repeat("W", 600),
		"assets/font.woff2":   strings.Repeat("F", 600),
		"assets/mod.mjs":      "export const x = 1;\n",
		"emptydir/.keep":      "",
		".env":                secretContents,
	}
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(parent, "secret.txt"), []byte(secretContents), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func testConfig(t *testing.T) Config {
	t.Helper()
	return Config{
		Port:          "3000",
		StaticDir:     newStaticDir(t),
		PreviewMode:   true,
		PublicSiteURL: "https://sherif.stride.kg",
		TrustProxy:    true,
	}
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// newTestApp builds an App from testConfig, optionally modified by mod.
func newTestApp(t *testing.T, mod func(*Config)) *App {
	t.Helper()
	cfg := testConfig(t)
	if mod != nil {
		mod(&cfg)
	}
	return newApp(cfg, discardLogger())
}

// do sends a request through the full handler chain.
func do(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func get(h http.Handler, target string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	return do(h, req)
}

// fakeStore is an in-memory Store.
type fakeStore struct {
	mu        sync.Mutex
	rows      []StoredRequest
	pingErr   error
	createErr error
	listErr   error
	pings     int
	closed    bool
}

func (f *fakeStore) CreateRequest(_ context.Context, req QuoteRequest) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return 0, f.createErr
	}
	id := int64(len(f.rows) + 1)
	f.rows = append(f.rows, StoredRequest{
		ID:        id,
		CreatedAt: time.Date(2026, 12, 17, 10, 30, 0, 0, time.UTC).Add(time.Duration(id) * time.Minute),
		Service:   req.Service,
		Params:    req.Params,
		Name:      req.Name,
		Phone:     req.Phone,
		Comment:   req.Comment,
		Source:    "site",
		Status:    "new",
	})
	return id, nil
}

func (f *fakeStore) ListRequests(_ context.Context, limit int) ([]StoredRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []StoredRequest
	for i := len(f.rows) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, f.rows[i])
	}
	return out, nil
}

func (f *fakeStore) Ping(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pings++
	return f.pingErr
}

func (f *fakeStore) Close() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
}

func (f *fakeStore) setPingErr(err error) {
	f.mu.Lock()
	f.pingErr = err
	f.mu.Unlock()
}

func (f *fakeStore) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.rows)
}

func (f *fakeStore) pingCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pings
}

var errFake = errors.New("fake failure")

// lockedBuffer is a goroutine-safe log sink.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
