package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func validPayload() map[string]any {
	return map[string]any{
		"service": "Личная охрана",
		"params":  map[string]string{"Количество охранников": "2", "Срок": "3 дня"},
		"name":    "  Иван   Петров ",
		"phone":   "+996 (555) 12-34-56",
		"comment": "Нужна охрана на мероприятие.\r\nВечером.",
		"consent": true,
		"website": "",
	}
}

func postJSON(h http.Handler, body any, headers ...string) *httptest.ResponseRecorder {
	var raw string
	switch b := body.(type) {
	case string:
		raw = b
	default:
		data, _ := json.Marshal(b)
		raw = string(data)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/requests", strings.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	return do(h, req)
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("response is not JSON: %q", rec.Body.String())
	}
	return m
}

func appWithStore(t *testing.T, mod func(*Config)) (*App, *fakeStore) {
	t.Helper()
	app := newTestApp(t, mod)
	st := &fakeStore{}
	app.SetStore(st)
	return app, st
}

func TestCreateRequestSuccess(t *testing.T) {
	app, st := appWithStore(t, nil)
	rec := postJSON(app.Handler(), validPayload())
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"ok":true,"id":1}` {
		t.Errorf("body = %s", got)
	}
	if rec.Header().Get("Content-Type") != "application/json; charset=utf-8" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers: %v", rec.Header())
	}
	rows, _ := st.ListRequests(context.Background(), 10)
	if len(rows) != 1 {
		t.Fatalf("stored %d rows", len(rows))
	}
	r := rows[0]
	if r.Service != "Личная охрана" || r.Name != "Иван Петров" || r.Phone != "+996555123456" ||
		r.Comment != "Нужна охрана на мероприятие.\nВечером." ||
		r.Params["Количество охранников"] != "2" || r.Params["Срок"] != "3 дня" || len(r.Params) != 2 {
		t.Errorf("stored %+v", r)
	}

	// Second request gets the next id; params may be omitted.
	p := validPayload()
	delete(p, "params")
	delete(p, "comment")
	p["service"] = "Инкассация"
	rec = postJSON(app.Handler(), p, "Content-Type", "application/json; charset=utf-8")
	if rec.Code != http.StatusCreated || decodeBody(t, rec)["id"] != float64(2) {
		t.Errorf("second request: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCreateRequestValidation(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(p map[string]any)
		code   string
		field  string
	}{
		{"service missing", func(p map[string]any) { delete(p, "service") }, "required", "service"},
		{"service blank", func(p map[string]any) { p["service"] = "  " }, "required", "service"},
		{"service unknown", func(p map[string]any) { p["service"] = "Охрана луны" }, "invalid", "service"},
		{"service wrong type", func(p map[string]any) { p["service"] = 5 }, "invalid", "service"},
		{"params too many", func(p map[string]any) {
			m := map[string]string{}
			for i := 0; i < 11; i++ {
				m["k"+strconv.Itoa(i)] = "v"
			}
			p["params"] = m
		}, "invalid", "params"},
		{"params key too long", func(p map[string]any) { p["params"] = map[string]string{strings.Repeat("к", 61): "v"} }, "invalid", "params"},
		{"params value too long", func(p map[string]any) { p["params"] = map[string]string{"k": strings.Repeat("я", 61)} }, "invalid", "params"},
		{"params empty key", func(p map[string]any) { p["params"] = map[string]string{" ": "v"} }, "invalid", "params"},
		{"params non-string value", func(p map[string]any) { p["params"] = map[string]any{"k": 1} }, "invalid", "params"},
		{"params not object", func(p map[string]any) { p["params"] = []string{"a"} }, "invalid", "params"},
		{"name missing", func(p map[string]any) { delete(p, "name") }, "required", "name"},
		{"name too short", func(p map[string]any) { p["name"] = " Я " }, "too_short", "name"},
		{"name too long", func(p map[string]any) { p["name"] = strings.Repeat("Ж", 81) }, "too_long", "name"},
		{"phone missing", func(p map[string]any) { delete(p, "phone") }, "required", "phone"},
		{"phone too few digits", func(p map[string]any) { p["phone"] = "+996 555 12" }, "invalid", "phone"},
		{"phone too many digits", func(p map[string]any) { p["phone"] = "+1234567890123456" }, "invalid", "phone"},
		{"phone letters only", func(p map[string]any) { p["phone"] = "call me" }, "invalid", "phone"},
		{"comment too long", func(p map[string]any) { p["comment"] = strings.Repeat("ю", 501) }, "too_long", "comment"},
		{"consent missing", func(p map[string]any) { delete(p, "consent") }, "required", "consent"},
		{"consent false", func(p map[string]any) { p["consent"] = false }, "required", "consent"},
		{"consent string", func(p map[string]any) { p["consent"] = "true" }, "invalid", "consent"},
	}
	app, st := appWithStore(t, nil)
	app.limiter = newRateLimiter(1000, time.Minute)
	h := app.Handler()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := validPayload()
			tc.mutate(p)
			rec := postJSON(h, p)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
			}
			body := decodeBody(t, rec)
			if body["error"] != tc.code || body["field"] != tc.field {
				t.Errorf("got %v, want error=%s field=%s", body, tc.code, tc.field)
			}
		})
	}
	if st.count() != 0 {
		t.Errorf("invalid requests were stored: %d", st.count())
	}

	// Boundary values that must be accepted.
	ok := []func(p map[string]any){
		func(p map[string]any) { p["name"] = "Ая" },
		func(p map[string]any) { p["name"] = strings.Repeat("Ж", 80) },
		func(p map[string]any) { p["phone"] = "555123456" },
		func(p map[string]any) { p["phone"] = "+123456789012345" },
		func(p map[string]any) { p["comment"] = strings.Repeat("ю", 500) },
		func(p map[string]any) {
			m := map[string]string{}
			for i := 0; i < 10; i++ {
				m[strings.Repeat("к", 59)+strconv.Itoa(i)] = strings.Repeat("я", 60)
			}
			p["params"] = m
		},
		func(p map[string]any) { p["service"] = " Охрана имущества " },
	}
	for i, mutate := range ok {
		p := validPayload()
		mutate(p)
		if rec := postJSON(h, p); rec.Code != http.StatusCreated {
			t.Errorf("boundary case %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}
}

func TestCreateRequestMalformedBodies(t *testing.T) {
	app, st := appWithStore(t, nil)
	app.limiter = newRateLimiter(1000, time.Minute)
	h := app.Handler()
	for _, body := range []string{"", "{", "not json", `[]`, `"text"`, `{"service":"Инкассация"} {"x":1}`, `{} garbage`} {
		rec := postJSON(h, body)
		if rec.Code != http.StatusBadRequest || decodeBody(t, rec)["error"] != "invalid_json" {
			t.Errorf("body %q: %d %s", body, rec.Code, rec.Body.String())
		}
	}

	big := validPayload()
	big["comment"] = strings.Repeat("x", 9000)
	rec := postJSON(h, big)
	if rec.Code != http.StatusRequestEntityTooLarge || decodeBody(t, rec)["error"] != "too_large" {
		t.Errorf("oversized body: %d %s", rec.Code, rec.Body.String())
	}
	if st.count() != 0 {
		t.Error("malformed requests were stored")
	}
}

func TestCreateRequestContentType(t *testing.T) {
	app, st := appWithStore(t, nil)
	app.limiter = newRateLimiter(1000, time.Minute)
	h := app.Handler()
	data, _ := json.Marshal(validPayload())
	for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded", "multipart/form-data; boundary=x", "application/jsonx"} {
		req := httptest.NewRequest(http.MethodPost, "/api/requests", strings.NewReader(string(data)))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		rec := do(h, req)
		if rec.Code != http.StatusUnsupportedMediaType || decodeBody(t, rec)["error"] != "unsupported_media_type" {
			t.Errorf("Content-Type %q: %d %s", ct, rec.Code, rec.Body.String())
		}
	}
	for _, ct := range []string{"application/json", "application/json; charset=utf-8", "Application/JSON"} {
		if rec := postJSON(h, validPayload(), "Content-Type", ct); rec.Code != http.StatusCreated {
			t.Errorf("Content-Type %q rejected: %d", ct, rec.Code)
		}
	}
	if st.count() != 3 {
		t.Errorf("stored %d, want 3", st.count())
	}
}

func TestCreateRequestHoneypot(t *testing.T) {
	app, st := appWithStore(t, nil)
	p := validPayload()
	p["website"] = "http://spam.example"
	p["phone"] = "bad" // honeypot wins over validation
	rec := postJSON(app.Handler(), p)
	if rec.Code != http.StatusCreated || strings.TrimSpace(rec.Body.String()) != `{"ok":true}` {
		t.Errorf("honeypot: %d %s", rec.Code, rec.Body.String())
	}
	if st.count() != 0 {
		t.Error("honeypot request was stored")
	}

	// Honeypot also fakes success when there is no database.
	rec = postJSON(newTestApp(t, nil).Handler(), p)
	if rec.Code != http.StatusCreated {
		t.Errorf("honeypot without store: %d", rec.Code)
	}
}

func TestCreateRequestOrigin(t *testing.T) {
	app, st := appWithStore(t, nil)
	app.limiter = newRateLimiter(1000, time.Minute)
	h := app.Handler()
	// httptest requests have Host "example.com".
	allowed := []string{"", "https://example.com", "http://example.com", "https://sherif.stride.kg", "https://SHERIF.stride.kg"}
	for _, origin := range allowed {
		if rec := postJSON(h, validPayload(), "Origin", origin); rec.Code != http.StatusCreated {
			t.Errorf("Origin %q rejected: %d", origin, rec.Code)
		}
	}
	denied := []string{"https://evil.example", "null", "https://sherif.stride.kg.evil.example", "https://example.com:8443", "garbage"}
	for _, origin := range denied {
		rec := postJSON(h, validPayload(), "Origin", origin)
		if rec.Code != http.StatusForbidden || decodeBody(t, rec)["error"] != "forbidden_origin" {
			t.Errorf("Origin %q: %d %s", origin, rec.Code, rec.Body.String())
		}
	}
	if st.count() != len(allowed) {
		t.Errorf("stored %d, want %d", st.count(), len(allowed))
	}
}

func TestCreateRequestRateLimit(t *testing.T) {
	app, st := appWithStore(t, nil)
	h := app.Handler()
	for i := 0; i < 5; i++ {
		if rec := postJSON(h, validPayload(), "X-Real-IP", "203.0.113.7"); rec.Code != http.StatusCreated {
			t.Fatalf("request %d: %d", i+1, rec.Code)
		}
	}
	rec := postJSON(h, validPayload(), "X-Real-IP", "203.0.113.7")
	if rec.Code != http.StatusTooManyRequests || decodeBody(t, rec)["error"] != "rate_limited" {
		t.Fatalf("6th request: %d %s", rec.Code, rec.Body.String())
	}
	ra, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if err != nil || ra < 1 || ra > 600 {
		t.Errorf("Retry-After = %q", rec.Header().Get("Retry-After"))
	}
	// Other clients are unaffected; X-Forwarded-For right-most entry counts.
	if rec := postJSON(h, validPayload(), "X-Forwarded-For", "203.0.113.7, 198.51.100.9"); rec.Code != http.StatusCreated {
		t.Errorf("other client: %d", rec.Code)
	}
	if st.count() != 6 {
		t.Errorf("stored %d, want 6", st.count())
	}
}

func TestCreateRequestRateLimitWithoutTrustedProxy(t *testing.T) {
	app, _ := appWithStore(t, func(c *Config) { c.TrustProxy = false })
	h := app.Handler()
	// Spoofed headers are ignored: all requests share RemoteAddr.
	for i := 0; i < 5; i++ {
		if rec := postJSON(h, validPayload(), "X-Real-IP", "10.0.0."+strconv.Itoa(i)); rec.Code != http.StatusCreated {
			t.Fatalf("request %d: %d", i+1, rec.Code)
		}
	}
	if rec := postJSON(h, validPayload(), "X-Real-IP", "10.0.0.99"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("6th request: %d, want 429", rec.Code)
	}
}

func TestCreateRequestUnavailable(t *testing.T) {
	rec := postJSON(newTestApp(t, nil).Handler(), validPayload())
	if rec.Code != http.StatusServiceUnavailable || decodeBody(t, rec)["error"] != "unavailable" {
		t.Errorf("no store: %d %s", rec.Code, rec.Body.String())
	}

	app, st := appWithStore(t, nil)
	st.createErr = errFake
	rec = postJSON(app.Handler(), validPayload())
	if rec.Code != http.StatusServiceUnavailable || decodeBody(t, rec)["error"] != "unavailable" {
		t.Errorf("store error: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAPIFallback(t *testing.T) {
	h := newTestApp(t, nil).Handler()
	rec := get(h, "/api/requests")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" {
		t.Errorf("GET /api/requests: %d Allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
	rec = do(h, httptest.NewRequest(http.MethodPost, "/api/status", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /api/status: %d", rec.Code)
	}
	rec = get(h, "/api/nope")
	if rec.Code != http.StatusNotFound || decodeBody(t, rec)["error"] != "not_found" {
		t.Errorf("GET /api/nope: %d %s", rec.Code, rec.Body.String())
	}
}

func TestStatus(t *testing.T) {
	// No store configured.
	rec := get(newTestApp(t, nil).Handler(), "/api/status")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"requests":false}` {
		t.Errorf("no store: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}

	app, st := appWithStore(t, nil)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	app.status.now = func() time.Time { return now }
	h := app.Handler()
	status := func() string { return strings.TrimSpace(get(h, "/api/status").Body.String()) }

	if got := status(); got != `{"requests":true}` {
		t.Errorf("healthy store: %s", got)
	}
	// Cached for ~30 s: a failing ping is not noticed immediately.
	st.setPingErr(errFake)
	now = now.Add(10 * time.Second)
	if got := status(); got != `{"requests":true}` || st.pingCount() != 1 {
		t.Errorf("cached: %s, pings=%d", got, st.pingCount())
	}
	now = now.Add(25 * time.Second)
	if got := status(); got != `{"requests":false}` || st.pingCount() != 2 {
		t.Errorf("after TTL: %s, pings=%d", got, st.pingCount())
	}
	st.setPingErr(nil)
	now = now.Add(31 * time.Second)
	if got := status(); got != `{"requests":true}` {
		t.Errorf("recovered: %s", got)
	}

	// A failed insert invalidates the cache.
	st.createErr = errFake
	st.setPingErr(errFake)
	postJSON(h, validPayload())
	if got := status(); got != `{"requests":false}` {
		t.Errorf("after failed insert: %s", got)
	}
}

type fakeNotifier struct {
	mu   sync.Mutex
	got  []QuoteRequest
	ids  []int64
	err  error
	done chan struct{}
}

func (f *fakeNotifier) NotifyRequest(_ context.Context, id int64, req QuoteRequest) error {
	f.mu.Lock()
	f.ids = append(f.ids, id)
	f.got = append(f.got, req)
	f.mu.Unlock()
	f.done <- struct{}{}
	return f.err
}

func TestNotificationAfterStore(t *testing.T) {
	app, _ := appWithStore(t, nil)
	n := &fakeNotifier{done: make(chan struct{}, 1)}
	app.notifier = n
	if rec := postJSON(app.Handler(), validPayload()); rec.Code != http.StatusCreated {
		t.Fatalf("status %d", rec.Code)
	}
	select {
	case <-n.done:
	case <-time.After(5 * time.Second):
		t.Fatal("notifier was not called")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.ids) != 1 || n.ids[0] != 1 || n.got[0].Phone != "+996555123456" {
		t.Errorf("notified %v %+v", n.ids, n.got)
	}
}

func TestNoPIIInLogs(t *testing.T) {
	var logs lockedBuffer
	app, st := appWithStore(t, nil)
	app.log = slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	n := &fakeNotifier{done: make(chan struct{}, 1), err: errFake}
	app.notifier = n
	h := app.Handler()

	p := validPayload()
	p["name"] = "Секретное Имя"
	p["phone"] = "+996700112233"
	p["comment"] = "секретный комментарий"
	if rec := postJSON(h, p, "X-Real-IP", "198.51.100.77"); rec.Code != http.StatusCreated {
		t.Fatalf("status %d", rec.Code)
	}
	<-n.done
	app.Shutdown(context.Background()) // waits for the notification goroutine

	st.createErr = errFake
	postJSON(h, p, "X-Real-IP", "198.51.100.77")

	out := logs.String()
	if !strings.Contains(out, "request stored") || !strings.Contains(out, "notification failed") {
		t.Fatalf("expected log lines missing: %s", out)
	}
	for _, secret := range []string{"Секретное", "700112233", "секретный", "198.51.100.77"} {
		if strings.Contains(out, secret) {
			t.Errorf("logs contain %q: %s", secret, out)
		}
	}
}

func TestClientIP(t *testing.T) {
	cases := []struct {
		name    string
		remote  string
		headers map[string][]string
		trust   bool
		want    string
	}{
		{"remote only", "192.0.2.1:1234", nil, true, "192.0.2.1"},
		{"x-real-ip", "10.0.0.1:1", map[string][]string{"X-Real-Ip": {" 203.0.113.5 "}}, true, "203.0.113.5"},
		{"x-real-ip preferred", "10.0.0.1:1", map[string][]string{"X-Real-Ip": {"203.0.113.5"}, "X-Forwarded-For": {"198.51.100.1"}}, true, "203.0.113.5"},
		{"xff right-most", "10.0.0.1:1", map[string][]string{"X-Forwarded-For": {"1.1.1.1, 2.2.2.2,3.3.3.3"}}, true, "3.3.3.3"},
		{"xff last header", "10.0.0.1:1", map[string][]string{"X-Forwarded-For": {"1.1.1.1", "4.4.4.4"}}, true, "4.4.4.4"},
		{"xff invalid falls back", "10.0.0.1:1", map[string][]string{"X-Forwarded-For": {"1.1.1.1, junk"}}, true, "10.0.0.1"},
		{"invalid x-real-ip falls through", "10.0.0.1:1", map[string][]string{"X-Real-Ip": {"junk"}, "X-Forwarded-For": {"5.5.5.5"}}, true, "5.5.5.5"},
		{"untrusted proxy", "10.0.0.1:1", map[string][]string{"X-Real-Ip": {"203.0.113.5"}, "X-Forwarded-For": {"5.5.5.5"}}, false, "10.0.0.1"},
		{"ipv6 remote", "[2001:db8::1]:443", nil, true, "2001:db8::1"},
		{"mapped ipv4", "[::ffff:192.0.2.9]:443", nil, true, "192.0.2.9"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = tc.remote
		for k, vs := range tc.headers {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		if got := clientIP(req, tc.trust); got != tc.want {
			t.Errorf("%s: clientIP = %q, want %q", tc.name, got, tc.want)
		}
	}

	if rateLimitKey("2001:db8:1:2:aaaa::1") != rateLimitKey("2001:db8:1:2:bbbb::2") {
		t.Error("IPv6 clients in one /64 should share a rate-limit key")
	}
	if rateLimitKey("192.0.2.1") == rateLimitKey("192.0.2.2") {
		t.Error("distinct IPv4 clients must not share a key")
	}
}

func TestNormalizeAndClean(t *testing.T) {
	phones := map[string]struct {
		phone  string
		digits int
	}{
		"+996 (555) 12-34-56": {"+996555123456", 12},
		" 0555 123 456 ":      {"0555123456", 10},
		"8-800+555":           {"8800555", 7},
		"++996555":            {"+996555", 6},
	}
	for in, want := range phones {
		p, d := normalizePhone(in)
		if p != want.phone || d != want.digits {
			t.Errorf("normalizePhone(%q) = %q, %d", in, p, d)
		}
	}
	rlo := string(rune(0x202E)) // right-to-left override
	if got := cleanLine(" Иван\t\n" + rlo + "Петров\x00 "); got != "Иван Петров" {
		t.Errorf("cleanLine = %q", got)
	}
	if got := cleanText("  строка 1\r\nстрока 2\rстрока 3\x07 "); got != "строка 1\nстрока 2\nстрока 3" {
		t.Errorf("cleanText = %q", got)
	}
}
