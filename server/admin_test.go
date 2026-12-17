package main

import (
	"context"
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	testAdminUser = "manager"
	testAdminPass = "very-secret-password"
)

func adminApp(t *testing.T, mod func(*Config)) (*App, *fakeStore) {
	t.Helper()
	return appWithStore(t, func(c *Config) {
		c.AdminUser = testAdminUser
		c.AdminPassword = testAdminPass
		if mod != nil {
			mod(c)
		}
	})
}

func adminGet(h http.Handler, target, user, pass string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if user != "" || pass != "" {
		req.SetBasicAuth(user, pass)
	}
	return do(h, req)
}

func TestAdminDisabled(t *testing.T) {
	cases := map[string]func(*Config){
		"no credentials":     func(c *Config) {},
		"no password":        func(c *Config) { c.AdminUser = "admin" },
		"no user":            func(c *Config) { c.AdminPassword = testAdminPass },
		"short password":     func(c *Config) { c.AdminUser, c.AdminPassword = "admin", "short-pass1" },
		"11 rune password":   func(c *Config) { c.AdminUser, c.AdminPassword = "admin", "пароль12345" },
		"preview mode, none": func(c *Config) { c.PreviewMode = true },
	}
	for name, mod := range cases {
		t.Run(name, func(t *testing.T) {
			app, _ := appWithStore(t, mod)
			rec := adminGet(app.Handler(), "/admin/requests", "admin", "short-pass1")
			if rec.Code != http.StatusNotFound {
				t.Errorf("status = %d, want 404", rec.Code)
			}
			if rec.Header().Get("WWW-Authenticate") != "" {
				t.Error("disabled admin must not ask for credentials")
			}
		})
	}
}

func TestAdminAuth(t *testing.T) {
	app, _ := adminApp(t, nil)
	h := app.Handler()
	for name, creds := range map[string][2]string{
		"none":           {"", ""},
		"wrong password": {testAdminUser, "wrong-password-123"},
		"wrong user":     {"admin", testAdminPass},
		"prefix":         {testAdminUser, testAdminPass[:12]},
	} {
		rec := adminGet(h, "/admin/requests", creds[0], creds[1])
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", name, rec.Code)
		}
		if got := rec.Header().Get("WWW-Authenticate"); !strings.HasPrefix(got, `Basic realm="sherif"`) {
			t.Errorf("%s: WWW-Authenticate = %q", name, got)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: Cache-Control = %q", name, rec.Header().Get("Cache-Control"))
		}
	}

	rec := adminGet(h, "/admin/requests", testAdminUser, testAdminPass)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid credentials: status = %d", rec.Code)
	}
}

func TestAdminBruteForceLimit(t *testing.T) {
	app, _ := adminApp(t, nil)
	h := app.Handler()
	for i := 0; i < adminFailureLimit; i++ {
		if rec := adminGet(h, "/admin/requests", testAdminUser, "nope-nope-nope"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i+1, rec.Code)
		}
	}
	rec := adminGet(h, "/admin/requests", testAdminUser, testAdminPass)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("after %d failures: %d", adminFailureLimit, rec.Code)
	}
	// A different client is not affected.
	req := httptest.NewRequest(http.MethodGet, "/admin/requests", nil)
	req.SetBasicAuth(testAdminUser, testAdminPass)
	req.Header.Set("X-Real-IP", "198.51.100.200")
	if rec := do(h, req); rec.Code != http.StatusOK {
		t.Errorf("other client: %d", rec.Code)
	}
}

func seedRequests(t *testing.T, st *fakeStore) {
	t.Helper()
	ctx := context.Background()
	reqs := []QuoteRequest{
		{Service: "Инкассация", Params: map[string]string{"Частота": "ежедневно"}, Name: "Первый Клиент", Phone: "+996555000001"},
		{Service: "Личная охрана", Params: map[string]string{"Охранников": "2"}, Name: "<script>alert(1)</script>", Phone: "+996555000002", Comment: "=HYPERLINK(\"http://evil\")"},
	}
	for _, r := range reqs {
		if _, err := st.CreateRequest(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAdminHTML(t *testing.T) {
	app, st := adminApp(t, func(c *Config) { c.PreviewMode = false })
	seedRequests(t, st)
	rec := adminGet(app.Handler(), "/admin/requests", testAdminUser, testAdminPass)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	h := rec.Header()
	if h.Get("Content-Type") != "text/html; charset=utf-8" || h.Get("Cache-Control") != "no-store" || h.Get("X-Robots-Tag") != "noindex" {
		t.Errorf("headers: %v", h)
	}
	body := rec.Body.String()
	// html/template writes "+" as "&#43;", which browsers decode back to "+".
	for _, want := range []string{"Первый Клиент", "Инкассация", "Частота: ежедневно", "&#43;996555000002", `href="tel:&#43;996555000001"`, "&lt;script&gt;alert(1)&lt;/script&gt;"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(body, "<script>alert(1)") {
		t.Error("HTML is not escaped")
	}
	// Newest first.
	if strings.Index(body, "996555000002") > strings.Index(body, "996555000001") {
		t.Error("rows are not ordered newest first")
	}

	// Preview mode keeps the stricter tag.
	app2, _ := adminApp(t, nil)
	rec = adminGet(app2.Handler(), "/admin/requests", testAdminUser, testAdminPass)
	if got := rec.Header().Get("X-Robots-Tag"); !strings.Contains(got, "noindex") {
		t.Errorf("preview X-Robots-Tag = %q", got)
	}
	if !strings.Contains(rec.Body.String(), "Заявок пока нет") {
		t.Error("empty state missing")
	}
}

func TestAdminCSV(t *testing.T) {
	app, st := adminApp(t, nil)
	seedRequests(t, st)
	rec := adminGet(app.Handler(), "/admin/requests?format=csv", testAdminUser, testAdminPass)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment;") {
		t.Errorf("Content-Disposition = %q", rec.Header().Get("Content-Disposition"))
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	body := strings.TrimPrefix(rec.Body.String(), "\xEF\xBB\xBF")
	records, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 || records[0][0] != "id" || records[1][0] != "2" || records[2][0] != "1" {
		t.Fatalf("records: %v", records)
	}
	if records[1][6] != `'=HYPERLINK("http://evil")` {
		t.Errorf("formula not neutralized: %q", records[1][6])
	}
	if records[2][3] != "Частота: ежедневно" || records[2][5] != "+996555000001" {
		t.Errorf("row: %v", records[2])
	}
}

func TestAdminStoreUnavailable(t *testing.T) {
	app := newTestApp(t, func(c *Config) { c.AdminUser, c.AdminPassword = testAdminUser, testAdminPass })
	if rec := adminGet(app.Handler(), "/admin/requests", testAdminUser, testAdminPass); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("no store: %d", rec.Code)
	}
	app2, st := adminApp(t, nil)
	st.listErr = errFake
	if rec := adminGet(app2.Handler(), "/admin/requests", testAdminUser, testAdminPass); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("list error: %d", rec.Code)
	}
}
