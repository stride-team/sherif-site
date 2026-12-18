package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestStaticServesFiles(t *testing.T) {
	h := newTestApp(t, nil).Handler()
	cases := []struct {
		path, body, ctype string
	}{
		{"/", indexHTML, "text/html; charset=utf-8"},
		{"/index.html", indexHTML, "text/html; charset=utf-8"},
		{"/uslugi/x/", serviceHTML, "text/html; charset=utf-8"},
		{"/uslugi/x/index.html", serviceHTML, "text/html; charset=utf-8"},
		{"/_astro/a.js", astroJS, "text/javascript; charset=utf-8"},
		{"/favicon.svg", faviconSVG, "image/svg+xml"},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			rec := get(h, tc.path)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if rec.Body.String() != tc.body {
				t.Errorf("unexpected body: %.80q", rec.Body.String())
			}
			if got := rec.Header().Get("Content-Type"); got != tc.ctype {
				t.Errorf("Content-Type = %q, want %q", got, tc.ctype)
			}
		})
	}
}

func TestStaticContentTypes(t *testing.T) {
	h := newTestApp(t, nil).Handler()
	cases := map[string]string{
		"/assets/photo.avif": "image/avif",
		"/assets/photo.webp": "image/webp",
		"/assets/font.woff2": "font/woff2",
		"/assets/mod.mjs":    "text/javascript; charset=utf-8",
		"/favicon.svg":       "image/svg+xml",
	}
	for p, want := range cases {
		rec := get(h, p)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d", p, rec.Code)
			continue
		}
		if got := rec.Header().Get("Content-Type"); got != want {
			t.Errorf("%s: Content-Type = %q, want %q", p, got, want)
		}
	}
}

func TestStaticHead(t *testing.T) {
	h := newTestApp(t, nil).Handler()
	rec := do(h, httptest.NewRequest(http.MethodHead, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("HEAD returned a body")
	}
	if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(len(indexHTML)) {
		t.Errorf("Content-Length = %q, want %d", got, len(indexHTML))
	}
}

func TestStaticSlashRedirect(t *testing.T) {
	h := newTestApp(t, nil).Handler()

	rec := get(h, "/uslugi/x?utm_source=test&a=1")
	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("status = %d, want 301", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "/uslugi/x/?utm_source=test&a=1" {
		t.Errorf("Location = %q", got)
	}

	rec = get(h, "/uslugi/x")
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/uslugi/x/" {
		t.Errorf("got %d Location=%q, want 301 /uslugi/x/", rec.Code, rec.Header().Get("Location"))
	}

	// Directories without index.html, and files with a trailing slash, are
	// not found (and never listed).
	for _, p := range []string{"/uslugi", "/uslugi/", "/emptydir", "/emptydir/", "/favicon.svg/", "/_astro/"} {
		rec := get(h, p)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", p, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "NOT-FOUND-MARKER") {
			t.Errorf("%s: body is not 404.html", p)
		}
	}
}

func TestLegacyServiceRedirects(t *testing.T) {
	h := newTestApp(t, nil).Handler()
	cases := []struct{ old, canonical string }{
		{"/uslugi/lichnaya-ohrana", "/services/personal-security/"},
		{"/uslugi/ohrana-imushchestva", "/services/property-security/"},
		{"/uslugi/inkassaciya", "/services/cash-in-transit/"},
	}
	for _, tc := range cases {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			for _, suffix := range []string{"", "/", "/index.html"} {
				const query = "?utm_source=legacy&label=one%20two"
				target := tc.old + suffix + query
				t.Run(method+" "+target, func(t *testing.T) {
					rec := do(h, httptest.NewRequest(method, target, nil))
					if rec.Code != http.StatusMovedPermanently {
						t.Fatalf("status = %d, want 301", rec.Code)
					}
					if got, want := rec.Header().Get("Location"), tc.canonical+query; got != want {
						t.Errorf("Location = %q, want %q", got, want)
					}
					if method == http.MethodHead && rec.Body.Len() != 0 {
						t.Errorf("HEAD returned a body")
					}
				})
			}
		}
		rec := do(h, httptest.NewRequest(http.MethodPost, tc.old, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s: status = %d, want 405", tc.old, rec.Code)
		}
	}
}

func TestStaticNotFound(t *testing.T) {
	h := newTestApp(t, nil).Handler()
	for _, p := range []string{"/nope", "/no/such/page/", "/uslugi/missing/", "/_astro/missing.js"} {
		rec := get(h, p)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", p, rec.Code)
		}
		if rec.Body.String() != notFoundHTML {
			t.Errorf("%s: body is not 404.html: %.60q", p, rec.Body.String())
		}
		if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
			t.Errorf("%s: Content-Type = %q", p, got)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s: Cache-Control = %q", p, got)
		}
		if rec.Header().Get("ETag") != "" {
			t.Errorf("%s: 404 must not carry an ETag", p)
		}
	}

	rec := do(h, httptest.NewRequest(http.MethodHead, "/nope", nil))
	if rec.Code != http.StatusNotFound || rec.Body.Len() != 0 {
		t.Errorf("HEAD /nope: status=%d body=%d bytes", rec.Code, rec.Body.Len())
	}
}

func TestStaticNotFoundWithout404Page(t *testing.T) {
	app := newTestApp(t, nil)
	if err := os.Remove(filepath.Join(app.cfg.StaticDir, "404.html")); err != nil {
		t.Fatal(err)
	}
	rec := get(app.Handler(), "/nope")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "404 page not found") {
		t.Errorf("body = %q", rec.Body.String())
	}
}

func TestStaticMissingDir(t *testing.T) {
	h := newTestApp(t, func(c *Config) { c.StaticDir = filepath.Join(t.TempDir(), "does-not-exist") }).Handler()
	if rec := get(h, "/"); rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
	if rec := get(h, "/healthz"); rec.Code != http.StatusOK {
		t.Errorf("healthz status = %d", rec.Code)
	}
}

func TestStaticPathTraversal(t *testing.T) {
	app := newTestApp(t, nil)
	h := app.Handler()
	paths := []string{
		"/../secret.txt",
		"/../../secret.txt",
		"/uslugi/../../secret.txt",
		"/uslugi/x/../../../secret.txt",
		"/./../secret.txt",
		`/..\secret.txt`,
		`/uslugi\..\..\secret.txt`,
		"/.env",
		"/uslugi/.env",
		"/C:/Windows/win.ini",
		"/secret.txt",
	}
	for _, p := range paths {
		t.Run(p, func(t *testing.T) {
			// Through the full stack (ServeMux may redirect to a clean path).
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.URL.Path, req.URL.RawPath = p, ""
			rec := do(h, req)
			if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), secretContents) {
				t.Fatalf("full stack served %s: status %d", p, rec.Code)
			}
			if rec.Code == http.StatusMovedPermanently {
				loc := rec.Header().Get("Location")
				if !strings.HasPrefix(loc, "/") || strings.HasPrefix(loc, "//") {
					t.Fatalf("unsafe redirect to %q", loc)
				}
			}

			// Directly against the static handler.
			rec = httptest.NewRecorder()
			app.static.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("static handler: status = %d, want 404", rec.Code)
			}
			if strings.Contains(rec.Body.String(), secretContents) {
				t.Fatal("static handler leaked the secret")
			}
		})
	}

	// Percent-encoded variants, parsed like a real request line.
	for _, target := range []string{"/%2e%2e/secret.txt", "/..%2fsecret.txt", "/..%5csecret.txt", "/%2e%2e%2f%2e%2e%2fsecret.txt", "/%2Eenv"} {
		rec := get(h, target)
		if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), secretContents) {
			t.Errorf("%s: status %d", target, rec.Code)
		}
	}
}

func TestCleanStaticPath(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"/", ".", true},
		{"/index.html", "index.html", true},
		{"/uslugi/x/", "uslugi/x", true},
		{"/../secret", "secret", true}, // cleaned to the root, never above it
		{"/a/../../b", "b", true},
		{"/.well-known/security.txt", ".well-known/security.txt", true},
		{"/.git/config", "", false},
		{"/a/.hidden", "", false},
		{`/a\b`, "", false},
		{"/c:/x", "", false},
		{"/a\x00b", "", false},
	}
	for _, tc := range cases {
		got, ok := cleanStaticPath(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("cleanStaticPath(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestStaticMethodNotAllowed(t *testing.T) {
	h := newTestApp(t, nil).Handler()
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		for _, p := range []string{"/", "/favicon.svg", "/nope", "/robots.txt", "/healthz"} {
			rec := do(h, httptest.NewRequest(m, p, nil))
			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s %s: status = %d, want 405", m, p, rec.Code)
			}
			if p == "/" && rec.Header().Get("Allow") != "GET, HEAD" {
				t.Errorf("%s %s: Allow = %q", m, p, rec.Header().Get("Allow"))
			}
		}
	}
}

func TestStaticCacheHeaders(t *testing.T) {
	h := newTestApp(t, nil).Handler()
	cases := map[string]string{
		"/_astro/a.js":        "public, max-age=31536000, immutable",
		"/":                   "no-cache",
		"/uslugi/x/":          "no-cache",
		"/index.html":         "no-cache",
		"/favicon.svg":        "public, max-age=3600",
		"/assets/photo.webp":  "public, max-age=3600",
		"/assets/font.woff2":  "public, max-age=3600",
		"/nope":               "no-cache",
		"/uslugi/x?utm=1&b=2": "public, max-age=3600", // the 301
	}
	for p, want := range cases {
		rec := get(h, p)
		if got := rec.Header().Get("Cache-Control"); got != want {
			t.Errorf("%s: Cache-Control = %q, want %q", p, got, want)
		}
	}
}

func gunzip(t *testing.T, b []byte) string {
	t.Helper()
	zr, err := gzip.NewReader(strings.NewReader(string(b)))
	if err != nil {
		t.Fatalf("not gzip: %v", err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestStaticGzip(t *testing.T) {
	h := newTestApp(t, nil).Handler()

	for p, want := range map[string]string{"/": indexHTML, "/_astro/a.js": astroJS, "/favicon.svg": faviconSVG, "/uslugi/x/": serviceHTML} {
		rec := get(h, p, "Accept-Encoding", "gzip, deflate, br")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", p, rec.Code)
		}
		if rec.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("%s: not gzipped", p)
			continue
		}
		if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
			t.Errorf("%s: missing Vary: Accept-Encoding", p)
		}
		// ServeContent leaves Content-Length to net/http when an encoding is
		// set; if present it must describe the compressed body.
		if got := rec.Header().Get("Content-Length"); got != "" && got != strconv.Itoa(rec.Body.Len()) {
			t.Errorf("%s: Content-Length %s != body %d", p, got, rec.Body.Len())
		}
		if rec.Body.Len() >= len(want) {
			t.Errorf("%s: gzip did not shrink the body", p)
		}
		if got := gunzip(t, rec.Body.Bytes()); got != want {
			t.Errorf("%s: decompressed body differs", p)
		}

		// Second request is served from the cache and must be identical.
		rec2 := get(h, p, "Accept-Encoding", "gzip")
		if rec2.Body.String() != rec.Body.String() {
			t.Errorf("%s: cached gzip body differs", p)
		}
	}

	// Without Accept-Encoding, or with gzip refused, the body is identity
	// but still varies on Accept-Encoding.
	for _, ae := range []string{"", "identity", "gzip;q=0", "br", "deflate, gzip; q=0"} {
		rec := get(h, "/_astro/a.js", "Accept-Encoding", ae)
		if rec.Header().Get("Content-Encoding") != "" {
			t.Errorf("AE %q: unexpected Content-Encoding", ae)
		}
		if rec.Body.String() != astroJS {
			t.Errorf("AE %q: body differs", ae)
		}
		if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
			t.Errorf("AE %q: missing Vary", ae)
		}
	}

	// Images and fonts are never compressed.
	for _, p := range []string{"/assets/photo.webp", "/assets/photo.avif", "/assets/font.woff2"} {
		rec := get(h, p, "Accept-Encoding", "gzip")
		if rec.Header().Get("Content-Encoding") != "" {
			t.Errorf("%s: images/fonts must not be gzipped", p)
		}
		if rec.Header().Get("Vary") != "" {
			t.Errorf("%s: unexpected Vary %q", p, rec.Header().Get("Vary"))
		}
	}

	// Tiny text files are not worth compressing.
	if rec := get(h, "/assets/mod.mjs", "Accept-Encoding", "gzip"); rec.Header().Get("Content-Encoding") != "" {
		t.Errorf("tiny file was gzipped")
	}

	// The 404 page is compressed too.
	rec := get(h, "/nope", "Accept-Encoding", "gzip")
	if rec.Code != http.StatusNotFound || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("404: status %d, encoding %q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
	if got := gunzip(t, rec.Body.Bytes()); got != notFoundHTML {
		t.Errorf("404 decompressed body differs")
	}
}

func TestStaticConditionalGet(t *testing.T) {
	h := newTestApp(t, nil).Handler()
	rec := get(h, "/")
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag")
	}
	rec = get(h, "/", "If-None-Match", etag)
	if rec.Code != http.StatusNotModified {
		t.Errorf("If-None-Match: status = %d, want 304", rec.Code)
	}

	gz := get(h, "/", "Accept-Encoding", "gzip")
	gzTag := gz.Header().Get("ETag")
	if gzTag == "" || gzTag == etag {
		t.Errorf("gzip ETag %q must differ from identity ETag %q", gzTag, etag)
	}
	rec = get(h, "/", "Accept-Encoding", "gzip", "If-None-Match", gzTag)
	if rec.Code != http.StatusNotModified {
		t.Errorf("gzip If-None-Match: status = %d, want 304", rec.Code)
	}
}

func TestAcceptsGzip(t *testing.T) {
	cases := map[string]bool{
		"":                         false,
		"gzip":                     true,
		"GZIP":                     true,
		"gzip, deflate, br":        true,
		"br;q=1.0, gzip;q=0.8":     true,
		"gzip;q=0":                 false,
		"gzip; q=0.0":              false,
		"deflate":                  false,
		"identity, *;q=0":          false,
		"x-gzip-not-really, zstd ": false,
	}
	for in, want := range cases {
		if got := acceptsGzip(in); got != want {
			t.Errorf("acceptsGzip(%q) = %v, want %v", in, got, want)
		}
	}
}
