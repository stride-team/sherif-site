package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// Files smaller than this are not worth compressing.
	minGzipSize = 256
	// Larger files are served uncompressed instead of being buffered.
	maxGzipSize = 8 << 20
	// Upper bound for the in-memory cache of gzipped files.
	gzipCacheLimit = 64 << 20
)

// contentTypes is used instead of mime.TypeByExtension for common types so
// that the result does not depend on the host's MIME database (on Windows it
// comes from the registry).
var contentTypes = map[string]string{
	".html":        "text/html; charset=utf-8",
	".htm":         "text/html; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".json":        "application/json",
	".map":         "application/json",
	".webmanifest": "application/manifest+json",
	".xml":         "application/xml; charset=utf-8",
	".txt":         "text/plain; charset=utf-8",
	".svg":         "image/svg+xml",
	".avif":        "image/avif",
	".webp":        "image/webp",
	".png":         "image/png",
	".jpg":         "image/jpeg",
	".jpeg":        "image/jpeg",
	".gif":         "image/gif",
	".ico":         "image/x-icon",
	".woff2":       "font/woff2",
	".woff":        "font/woff",
	".ttf":         "font/ttf",
	".otf":         "font/otf",
	".pdf":         "application/pdf",
	".mp4":         "video/mp4",
	".webm":        "video/webm",
	".wasm":        "application/wasm",
}

// compressible lists the text types that are gzipped on the fly.
// Images and fonts are already compressed and are never gzipped.
var compressible = map[string]bool{
	".html":        true,
	".css":         true,
	".js":          true,
	".mjs":         true,
	".svg":         true,
	".json":        true,
	".xml":         true,
	".txt":         true,
	".webmanifest": true,
}

// legacyServiceRoutes preserves links to the site's previous service URLs.
// All destinations are fixed, same-origin paths in the Astro build.
var legacyServiceRoutes = map[string]string{
	"/uslugi/lichnaya-ohrana":     "/services/personal-security/",
	"/uslugi/ohrana-imushchestva": "/services/property-security/",
	"/uslugi/inkassaciya":         "/services/cash-in-transit/",
}

// staticHandler serves the Astro build output (directory format with
// trailing slashes) from a directory.
type staticHandler struct {
	dir  string
	fsys fs.FS
	log  *slog.Logger
	gz   *gzipCache
}

func newStaticHandler(dir string, logger *slog.Logger) *staticHandler {
	return &staticHandler{
		dir:  dir,
		fsys: os.DirFS(dir),
		log:  logger,
		gz:   newGzipCache(gzipCacheLimit),
	}
}

// checkRoot logs a warning when the static directory looks wrong. Serving
// continues either way.
func (h *staticHandler) checkRoot() {
	if _, err := fs.Stat(h.fsys, "index.html"); err != nil {
		h.log.Warn("static dir has no index.html", "static_dir", h.dir)
	}
	if _, err := fs.Stat(h.fsys, "404.html"); err != nil {
		h.log.Warn("static dir has no 404.html; a plain-text 404 will be used", "static_dir", h.dir)
	}
}

func (h *staticHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "405 method not allowed", http.StatusMethodNotAllowed)
		return
	}

	urlPath := r.URL.Path
	if !strings.HasPrefix(urlPath, "/") {
		urlPath = "/" + urlPath
	}
	legacyPath := strings.TrimSuffix(strings.TrimSuffix(urlPath, "/index.html"), "/")
	if target, ok := legacyServiceRoutes[legacyPath]; ok {
		redirectStatic(w, r, target)
		return
	}
	name, ok := cleanStaticPath(urlPath)
	if !ok {
		h.notFound(w, r)
		return
	}

	// "/" and "/dir/" map to the directory's index.html.
	if name == "." || strings.HasSuffix(urlPath, "/") {
		index := "index.html"
		if name != "." {
			index = name + "/index.html"
		}
		if !h.serveRegular(w, r, index) {
			h.notFound(w, r)
		}
		return
	}

	fi, err := fs.Stat(h.fsys, name)
	switch {
	case err != nil:
		h.notFound(w, r)
	case fi.Mode().IsRegular():
		if !h.serveRegular(w, r, name) {
			h.notFound(w, r)
		}
	case fi.IsDir() && h.isRegular(name+"/index.html"):
		// "/dir" -> "/dir/", keeping the query string. Leading slashes are
		// collapsed so the target can never be "//host" (open redirect).
		target := "/" + strings.TrimLeft(r.URL.EscapedPath(), "/") + "/"
		redirectStatic(w, r, target)
	default:
		// Directories without index.html are never listed.
		h.notFound(w, r)
	}
}

func redirectStatic(w http.ResponseWriter, r *http.Request, target string) {
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		target += "?" + r.URL.RawQuery
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.Redirect(w, r, target, http.StatusMovedPermanently)
}

// cleanStaticPath turns a URL path into an fs.FS name. It rejects paths that
// could escape the root or address hidden files.
func cleanStaticPath(urlPath string) (string, bool) {
	if strings.ContainsAny(urlPath, "\\:\x00") {
		return "", false
	}
	name := strings.TrimPrefix(path.Clean("/"+urlPath), "/")
	if name == "" {
		return ".", true
	}
	if !fs.ValidPath(name) {
		return "", false
	}
	for _, seg := range strings.Split(name, "/") {
		if strings.HasPrefix(seg, ".") && seg != ".well-known" {
			return "", false
		}
	}
	return name, true
}

func (h *staticHandler) isRegular(name string) bool {
	fi, err := fs.Stat(h.fsys, name)
	return err == nil && fi.Mode().IsRegular()
}

// serveRegular serves name with status 200 if it is a regular file.
func (h *staticHandler) serveRegular(w http.ResponseWriter, r *http.Request, name string) bool {
	f, err := h.fsys.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	h.serveFile(w, r, name, f, fi, http.StatusOK)
	return true
}

// notFound responds 404 with the body of 404.html.
func (h *staticHandler) notFound(w http.ResponseWriter, r *http.Request) {
	if f, err := h.fsys.Open("404.html"); err == nil {
		defer f.Close()
		if fi, err := f.Stat(); err == nil && fi.Mode().IsRegular() {
			h.serveFile(w, r, "404.html", f, fi, http.StatusNotFound)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.Error(w, "404 page not found", http.StatusNotFound)
}

func (h *staticHandler) serveFile(w http.ResponseWriter, r *http.Request, name string, f fs.File, fi fs.FileInfo, status int) {
	hdr := w.Header()
	ext := strings.ToLower(path.Ext(name))
	if ct := contentTypeFor(ext); ct != "" {
		hdr.Set("Content-Type", ct)
	}
	hdr.Set("Cache-Control", cacheControlFor(name, ext))
	etag := `"` + strconv.FormatInt(fi.ModTime().UnixNano(), 36) + "-" + strconv.FormatInt(fi.Size(), 36)

	var content io.ReadSeeker
	if compressible[ext] {
		hdr.Add("Vary", "Accept-Encoding")
		if fi.Size() >= minGzipSize && fi.Size() <= maxGzipSize && acceptsGzip(r.Header.Get("Accept-Encoding")) {
			if gz, err := h.gz.get(name, fi, f); err == nil {
				hdr.Set("Content-Encoding", "gzip")
				content = bytes.NewReader(gz)
				etag += "-gz"
			} else {
				h.log.Warn("gzip failed; serving uncompressed", "path", name, "err", err.Error())
				if s, ok := f.(io.Seeker); ok {
					if _, err := s.Seek(0, io.SeekStart); err != nil {
						http.Error(w, "500 internal server error", http.StatusInternalServerError)
						return
					}
				}
			}
		}
	}
	if content == nil {
		if rs, ok := f.(io.ReadSeeker); ok {
			content = rs
		} else {
			data, err := io.ReadAll(f)
			if err != nil {
				http.Error(w, "500 internal server error", http.StatusInternalServerError)
				return
			}
			content = bytes.NewReader(data)
		}
	}
	etag += `"`

	if status == http.StatusOK {
		// ServeContent handles HEAD, Range and conditional requests (304).
		hdr.Set("ETag", etag)
		http.ServeContent(w, r, "", fi.ModTime(), content)
		return
	}

	size, err := content.Seek(0, io.SeekEnd)
	if err == nil {
		_, err = content.Seek(0, io.SeekStart)
	}
	if err != nil {
		http.Error(w, "500 internal server error", http.StatusInternalServerError)
		return
	}
	hdr.Set("Content-Length", strconv.FormatInt(size, 10))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, content)
	}
}

func contentTypeFor(ext string) string {
	if ct, ok := contentTypes[ext]; ok {
		return ct
	}
	return mime.TypeByExtension(ext)
}

func cacheControlFor(name, ext string) string {
	switch {
	case strings.HasPrefix(name, "_astro/"):
		return "public, max-age=31536000, immutable"
	case ext == ".html":
		return "no-cache"
	default:
		return "public, max-age=3600"
	}
}

// acceptsGzip reports whether an Accept-Encoding header allows gzip
// (an explicit "gzip" token with a non-zero q-value).
func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		token, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(token), "gzip") {
			continue
		}
		q := 1.0
		for _, p := range strings.Split(params, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					q = f
				}
			}
		}
		return q > 0
	}
	return false
}

// gzipCache keeps gzipped copies of static files in memory. The static
// directory is immutable in production, so each file is compressed once.
type gzipCache struct {
	mu      sync.Mutex
	limit   int64
	used    int64
	entries map[string]gzipEntry
}

type gzipEntry struct {
	modTime time.Time
	size    int64
	data    []byte
}

func newGzipCache(limit int64) *gzipCache {
	return &gzipCache{limit: limit, entries: make(map[string]gzipEntry)}
}

func (c *gzipCache) get(name string, fi fs.FileInfo, r io.Reader) ([]byte, error) {
	c.mu.Lock()
	e, ok := c.entries[name]
	c.mu.Unlock()
	if ok && e.size == fi.Size() && e.modTime.Equal(fi.ModTime()) {
		return e.data, nil
	}

	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(zw, r); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	data := buf.Bytes()

	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.entries[name]; ok {
		c.used -= int64(len(old.data))
		delete(c.entries, name)
	}
	if c.used+int64(len(data)) <= c.limit {
		c.entries[name] = gzipEntry{modTime: fi.ModTime(), size: fi.Size(), data: data}
		c.used += int64(len(data))
	}
	return data, nil
}
