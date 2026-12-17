package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// contentSecurityPolicy is deliberately minimal: the HTML carries its own
	// CSP meta tag with script/style hashes, and adding script-src, style-src
	// or default-src here would break it.
	contentSecurityPolicy = "frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'"

	statusCacheTTL     = 30 * time.Second
	statusPingTimeout  = 2 * time.Second
	dbConnectTimeout   = 10 * time.Second
	dbRetryInterval    = 15 * time.Second
	requestRateLimit   = 5
	requestRateWindow  = 10 * time.Minute
	adminFailureLimit  = 10
	adminFailureWindow = 10 * time.Minute
)

// App holds the shared state of the HTTP server.
type App struct {
	cfg       Config
	log       *slog.Logger
	static    *staticHandler
	limiter   *rateLimiter
	adminFail *rateLimiter
	notifier  Notifier
	status    *statusCache

	adminUserHash [32]byte
	adminPassHash [32]byte

	mu    sync.RWMutex
	store Store

	// bg tracks background goroutines (database connector, notifications)
	// so that shutdown can wait for them.
	bg sync.WaitGroup

	// dbRetryInterval is a field so tests can shorten it.
	dbRetryInterval time.Duration
}

func newApp(cfg Config, logger *slog.Logger) *App {
	a := &App{
		cfg:             cfg,
		log:             logger,
		static:          newStaticHandler(cfg.StaticDir, logger),
		limiter:         newRateLimiter(requestRateLimit, requestRateWindow),
		adminFail:       newRateLimiter(adminFailureLimit, adminFailureWindow),
		status:          newStatusCache(statusCacheTTL),
		dbRetryInterval: dbRetryInterval,
	}
	if cfg.telegramEnabled() {
		a.notifier = newTelegramNotifier(cfg.TelegramBotToken, cfg.TelegramChatID)
	}
	if cfg.adminEnabled() {
		a.adminUserHash = sha256.Sum256([]byte(cfg.AdminUser))
		a.adminPassHash = sha256.Sum256([]byte(cfg.AdminPassword))
	}
	return a
}

func (a *App) logStartup() {
	a.log.Info("starting",
		"static_dir", a.cfg.StaticDir,
		"preview_mode", a.cfg.PreviewMode,
		"public_site_url", a.cfg.PublicSiteURL,
		"database_configured", a.cfg.DatabaseURL != "",
		"telegram_enabled", a.cfg.telegramEnabled(),
		"admin_enabled", a.cfg.adminEnabled(),
		"trust_proxy", a.cfg.TrustProxy,
	)
	if a.cfg.DatabaseURL == "" {
		a.log.Warn("DATABASE_URL is not set; quote requests are disabled")
	}
	if a.cfg.AdminUser != "" && !a.cfg.adminEnabled() {
		a.log.Warn("admin is disabled: ADMIN_PASSWORD must be set and at least 12 characters long")
	}
	if (a.cfg.TelegramBotToken == "") != (a.cfg.TelegramChatID == "") {
		a.log.Warn("telegram notifications are disabled: set both TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID")
	}
	a.static.checkRoot()
}

// Handler returns the root HTTP handler with all routes and middleware.
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.handleHealthz)
	mux.HandleFunc("GET /robots.txt", a.handleRobots)
	mux.HandleFunc("GET /api/status", a.handleStatus)
	mux.HandleFunc("POST /api/requests", a.handleCreateRequest)
	mux.HandleFunc("/api/", a.handleAPIFallback)
	if a.cfg.adminEnabled() {
		mux.HandleFunc("GET /admin/requests", a.handleAdmin)
	}
	mux.Handle("/", a.static)
	return a.accessLog(a.securityHeaders(mux))
}

// SetStore installs (or replaces) the persistence backend.
func (a *App) SetStore(s Store) {
	a.mu.Lock()
	a.store = s
	a.mu.Unlock()
	a.status.invalidate()
}

func (a *App) getStore() Store {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.store
}

// startDatabase connects, pings and migrates in the background. It never
// fails the process: while the database is unreachable the site keeps serving
// static files with requests disabled, and the connection is retried.
func (a *App) startDatabase(ctx context.Context, databaseURL string) {
	a.bg.Add(1)
	go func() {
		defer a.bg.Done()
		a.connectLoop(ctx, func(ctx context.Context) (Store, error) {
			return openPGStore(ctx, databaseURL)
		})
	}()
}

func (a *App) connectLoop(ctx context.Context, open func(context.Context) (Store, error)) {
	for attempt := 1; ; attempt++ {
		attemptCtx, cancel := context.WithTimeout(ctx, dbConnectTimeout)
		st, err := open(attemptCtx)
		cancel()
		if err == nil {
			if ctx.Err() != nil {
				st.Close()
				return
			}
			a.SetStore(st)
			a.log.Info("database ready", "attempt", attempt)
			return
		}
		if errors.Is(err, errInvalidDatabaseURL) {
			a.log.Error("database disabled", "err", err.Error())
			return
		}
		if ctx.Err() != nil {
			return
		}
		a.log.Error("database unavailable; quote requests disabled until it is reachable",
			"err", err.Error(), "attempt", attempt, "retry_in", a.dbRetryInterval.String())
		t := time.NewTimer(a.dbRetryInterval)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// Shutdown waits for background work (bounded by ctx) and closes the store.
func (a *App) Shutdown(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		a.bg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		a.log.Warn("shutdown deadline reached before background work finished")
	}
	if st := a.getStore(); st != nil {
		st.Close()
	}
}

func (a *App) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, "ok")
}

func (a *App) handleRobots(w http.ResponseWriter, _ *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=3600")
	_, _ = io.WriteString(w, a.robotsTxt())
}

func (a *App) robotsTxt() string {
	if a.cfg.PreviewMode {
		return "User-agent: *\nDisallow: /\n"
	}
	return fmt.Sprintf("User-agent: *\nAllow: /\nDisallow: /admin/\nDisallow: /api/\nSitemap: %s/sitemap.xml\n", a.cfg.PublicSiteURL)
}

func (a *App) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"requests": a.requestsAvailable(r.Context())})
}

// requestsAvailable reports whether a store is configured and its last
// (cached) ping succeeded.
func (a *App) requestsAvailable(ctx context.Context) bool {
	st := a.getStore()
	if st == nil {
		return false
	}
	ok, changed := a.status.check(ctx, st)
	if changed {
		if ok {
			a.log.Info("database ping ok")
		} else {
			a.log.Warn("database ping failed; quote requests reported as unavailable")
		}
	}
	return ok
}

// handleAPIFallback answers unknown /api/ paths and wrong methods with JSON.
func (a *App) handleAPIFallback(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/status":
		w.Header().Set("Allow", "GET, HEAD")
		writeJSON(w, http.StatusMethodNotAllowed, apiError{Error: "method_not_allowed"})
	case "/api/requests":
		w.Header().Set("Allow", "POST")
		writeJSON(w, http.StatusMethodNotAllowed, apiError{Error: "method_not_allowed"})
	default:
		writeJSON(w, http.StatusNotFound, apiError{Error: "not_found"})
	}
}

func (a *App) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		if forwardedHTTPS(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if a.cfg.PreviewMode {
			h.Set("X-Robots-Tag", "noindex, nofollow")
		}
		next.ServeHTTP(w, r)
	})
}

func forwardedHTTPS(r *http.Request) bool {
	proto, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

// accessLog logs method, path (never the query string), status and timing.
// It never logs request bodies, IP addresses or other personal data.
func (a *App) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		a.log.Info("http",
			"method", r.Method,
			"path", r.URL.Path,
			"status", status,
			"bytes", rec.bytes,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 && code >= 200 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += int64(n)
	return n, err
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// statusCache caches the result of the store ping used by /api/status.
type statusCache struct {
	mu        sync.Mutex
	ttl       time.Duration
	now       func() time.Time
	checkedAt time.Time
	ok        bool
	valid     bool
}

func newStatusCache(ttl time.Duration) *statusCache {
	return &statusCache{ttl: ttl, now: time.Now}
}

// check returns the cached ping result, pinging st when the cache is stale.
// changed reports whether the result differs from the previous one.
func (c *statusCache) check(ctx context.Context, st Store) (ok, changed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if c.valid && now.Sub(c.checkedAt) < c.ttl {
		return c.ok, false
	}
	pingCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), statusPingTimeout)
	defer cancel()
	prev, hadPrev := c.ok, c.valid
	c.ok = st.Ping(pingCtx) == nil
	c.checkedAt = now
	c.valid = true
	return c.ok, !hadPrev || prev != c.ok
}

func (c *statusCache) invalidate() {
	c.mu.Lock()
	c.valid = false
	c.mu.Unlock()
}
