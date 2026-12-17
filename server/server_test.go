package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// requestsForHeaderTests covers static, dynamic, API and error responses.
func requestsForHeaderTests() []*http.Request {
	post := httptest.NewRequest(http.MethodPost, "/api/requests", strings.NewReader("x"))
	post.Header.Set("Content-Type", "text/plain")
	return []*http.Request{
		httptest.NewRequest(http.MethodGet, "/", nil),
		httptest.NewRequest(http.MethodGet, "/_astro/a.js", nil),
		httptest.NewRequest(http.MethodGet, "/nope", nil),
		httptest.NewRequest(http.MethodGet, "/uslugi/x", nil),
		httptest.NewRequest(http.MethodGet, "/healthz", nil),
		httptest.NewRequest(http.MethodGet, "/robots.txt", nil),
		httptest.NewRequest(http.MethodGet, "/api/status", nil),
		httptest.NewRequest(http.MethodGet, "/api/unknown", nil),
		httptest.NewRequest(http.MethodDelete, "/", nil),
		post,
	}
}

func TestSecurityHeaders(t *testing.T) {
	want := map[string]string{
		"X-Content-Type-Options":     "nosniff",
		"Referrer-Policy":            "strict-origin-when-cross-origin",
		"Permissions-Policy":         "camera=(), microphone=(), geolocation=()",
		"X-Frame-Options":            "DENY",
		"Cross-Origin-Opener-Policy": "same-origin",
		"Content-Security-Policy":    "frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'",
	}
	h := newTestApp(t, nil).Handler()
	for _, req := range requestsForHeaderTests() {
		rec := do(h, req)
		name := req.Method + " " + req.URL.Path
		for k, v := range want {
			if got := rec.Header().Get(k); got != v {
				t.Errorf("%s: %s = %q, want %q", name, k, got, v)
			}
		}
		csp := rec.Header().Get("Content-Security-Policy")
		for _, banned := range []string{"script-src", "style-src", "default-src"} {
			if strings.Contains(csp, banned) {
				t.Errorf("%s: CSP must not contain %s", name, banned)
			}
		}
		if rec.Header().Get("Strict-Transport-Security") != "" {
			t.Errorf("%s: HSTS sent without X-Forwarded-Proto: https", name)
		}
	}
}

func TestHSTSOnlyBehindHTTPS(t *testing.T) {
	h := newTestApp(t, nil).Handler()
	cases := map[string]bool{"https": true, "HTTPS": true, "https, http": true, "http": false, "": false}
	for proto, wantHSTS := range cases {
		rec := get(h, "/", "X-Forwarded-Proto", proto)
		got := rec.Header().Get("Strict-Transport-Security")
		if wantHSTS && got != "max-age=31536000" {
			t.Errorf("proto %q: HSTS = %q", proto, got)
		}
		if !wantHSTS && got != "" {
			t.Errorf("proto %q: unexpected HSTS %q", proto, got)
		}
	}
}

func TestRobotsTagPreviewMode(t *testing.T) {
	preview := newTestApp(t, nil).Handler()
	for _, req := range requestsForHeaderTests() {
		if got := do(preview, req).Header().Get("X-Robots-Tag"); got != "noindex, nofollow" {
			t.Errorf("preview %s %s: X-Robots-Tag = %q", req.Method, req.URL.Path, got)
		}
	}
	live := newTestApp(t, func(c *Config) { c.PreviewMode = false }).Handler()
	for _, req := range requestsForHeaderTests() {
		if got := do(live, req).Header().Get("X-Robots-Tag"); got != "" {
			t.Errorf("live %s %s: unexpected X-Robots-Tag %q", req.Method, req.URL.Path, got)
		}
	}
}

func TestRobotsTxt(t *testing.T) {
	rec := get(newTestApp(t, nil).Handler(), "/robots.txt")
	if rec.Code != http.StatusOK || rec.Body.String() != "User-agent: *\nDisallow: /\n" {
		t.Errorf("preview robots.txt: %d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}

	live := newTestApp(t, func(c *Config) {
		c.PreviewMode = false
		c.PublicSiteURL = "https://example.kg"
	}).Handler()
	rec = get(live, "/robots.txt")
	want := "User-agent: *\nAllow: /\nDisallow: /admin/\nDisallow: /api/\nSitemap: https://example.kg/sitemap.xml\n"
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("live robots.txt: %d %q", rec.Code, rec.Body.String())
	}

	if rec := do(live, httptest.NewRequest(http.MethodHead, "/robots.txt", nil)); rec.Code != http.StatusOK {
		t.Errorf("HEAD robots.txt: %d", rec.Code)
	}
}

func TestHealthz(t *testing.T) {
	st := &fakeStore{}
	app := newTestApp(t, nil)
	app.SetStore(st)
	rec := get(app.Handler(), "/healthz")
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Errorf("healthz: %d %q", rec.Code, rec.Body.String())
	}
	if st.pingCount() != 0 {
		t.Errorf("healthz must not touch the database")
	}
}

func TestLoadConfig(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	c := loadConfig(env(nil))
	if c.Port != "3000" || c.StaticDir != "/app/dist" || !c.PreviewMode || !c.TrustProxy ||
		c.PublicSiteURL != "https://sherif.stride.kg" || c.adminEnabled() || c.telegramEnabled() || c.DatabaseURL != "" {
		t.Errorf("defaults: %+v", c)
	}
	if err := c.validate(); err != nil {
		t.Errorf("defaults invalid: %v", err)
	}
	if c.publicHost() != "sherif.stride.kg" {
		t.Errorf("publicHost = %q", c.publicHost())
	}

	c = loadConfig(env(map[string]string{
		"PORT": "8080", "STATIC_DIR": "/srv", "PREVIEW_MODE": "false", "TRUST_PROXY": "false",
		"PUBLIC_SITE_URL": "https://example.kg/", "ADMIN_USER": "admin", "ADMIN_PASSWORD": "correct horse battery",
		"TELEGRAM_BOT_TOKEN": "t", "TELEGRAM_CHAT_ID": "1",
	}))
	if c.Port != "8080" || c.StaticDir != "/srv" || c.PreviewMode || c.TrustProxy ||
		c.PublicSiteURL != "https://example.kg" || !c.adminEnabled() || !c.telegramEnabled() {
		t.Errorf("custom: %+v", c)
	}

	// Only the literal "false" disables preview mode / proxy trust.
	for _, v := range []string{"0", "no", "FALSE", "False", " false", "true", ""} {
		c := loadConfig(env(map[string]string{"PREVIEW_MODE": v, "TRUST_PROXY": v}))
		if !c.PreviewMode || !c.TrustProxy {
			t.Errorf("value %q must not disable PREVIEW_MODE/TRUST_PROXY", v)
		}
	}

	// Admin needs both values and a password of at least 12 characters.
	for _, tc := range []struct {
		user, pass string
		want       bool
	}{
		{"admin", "", false},
		{"", "123456789012", false},
		{"admin", "12345678901", false},
		{"admin", "123456789012", true},
		{"admin", "пароль-12345", true}, // 12 runes
	} {
		c := loadConfig(env(map[string]string{"ADMIN_USER": tc.user, "ADMIN_PASSWORD": tc.pass}))
		if c.adminEnabled() != tc.want {
			t.Errorf("admin %q/%q: enabled = %v", tc.user, tc.pass, c.adminEnabled())
		}
	}

	for _, port := range []string{"0", "70000", "abc", "-1"} {
		c := loadConfig(env(map[string]string{"PORT": port}))
		if c.validate() == nil {
			t.Errorf("PORT %q accepted", port)
		}
	}
	if loadConfig(env(map[string]string{"PUBLIC_SITE_URL": "sherif.stride.kg"})).validate() == nil {
		t.Error("PUBLIC_SITE_URL without scheme accepted")
	}
}

func TestHealthcheck(t *testing.T) {
	var status atomic.Int32
	status.Store(http.StatusOK)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(int(status.Load()))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	_, port, _ := net.SplitHostPort(u.Host)

	var stderr bytes.Buffer
	if code := runHealthcheck(port, &stderr); code != 0 {
		t.Errorf("healthy: exit %d (%s)", code, stderr.String())
	}
	status.Store(http.StatusServiceUnavailable)
	if code := runHealthcheck(port, io.Discard); code != 1 {
		t.Errorf("503: exit %d, want 1", code)
	}
	if code := runHealthcheck("not-a-port", io.Discard); code != 1 {
		t.Errorf("bad port: exit %d, want 1", code)
	}
	srv.Close()
	if code := runHealthcheck(port, io.Discard); code != 1 {
		t.Errorf("closed server: exit %d, want 1", code)
	}

	// A hanging server must not block longer than the timeout.
	block := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	defer close(block)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := checkHealth(ctx, slow.URL+"/healthz"); err == nil {
		t.Error("hanging server reported healthy")
	}
	if time.Since(start) > 2*time.Second {
		t.Error("checkHealth ignored the deadline")
	}
}

// TestServeLifecycle starts the real server on a random port, probes it with
// the healthcheck and shuts it down via context cancellation.
func TestServeLifecycle(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	cfg := testConfig(t)
	cfg.Port = port

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, cfg, discardLogger(), ln) }()

	deadline := time.Now().Add(5 * time.Second)
	for runHealthcheck(port, io.Discard) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("server did not become healthy")
		}
		time.Sleep(20 * time.Millisecond)
	}
	resp, err := http.Get("http://127.0.0.1:" + port + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "INDEX-MARKER") {
		t.Errorf("GET /: %d", resp.StatusCode)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve returned %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serve did not stop")
	}
}

func TestConnectLoopRetriesUntilReady(t *testing.T) {
	app := newTestApp(t, nil)
	app.dbRetryInterval = 10 * time.Millisecond
	st := &fakeStore{}
	var attempts atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		app.connectLoop(context.Background(), func(context.Context) (Store, error) {
			if attempts.Add(1) < 3 {
				return nil, errors.New("connection refused")
			}
			return st, nil
		})
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("connectLoop did not finish")
	}
	if attempts.Load() != 3 {
		t.Errorf("attempts = %d, want 3", attempts.Load())
	}
	if app.getStore() != Store(st) {
		t.Error("store was not installed")
	}
	if !app.requestsAvailable(context.Background()) {
		t.Error("requests should be available once the store is ready")
	}

	// Cancellation stops the loop, and an invalid URL is not retried.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	app2 := newTestApp(t, nil)
	app2.connectLoop(ctx, func(context.Context) (Store, error) { return nil, errors.New("down") })
	app2.connectLoop(context.Background(), func(context.Context) (Store, error) { return nil, errInvalidDatabaseURL })
	if app2.getStore() != nil {
		t.Error("unexpected store")
	}
}

func TestShutdownClosesStore(t *testing.T) {
	app := newTestApp(t, nil)
	st := &fakeStore{}
	app.SetStore(st)
	app.Shutdown(context.Background())
	if !st.closed {
		t.Error("store not closed on shutdown")
	}
}
