package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// TestPostgresIntegration runs only when TEST_DATABASE_URL is set (CI
// provides Postgres). It works in a throwaway schema and drops it afterwards.
func TestPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	schema := fmt.Sprintf("sherif_test_%d", time.Now().UnixNano())
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer ccancel()
		_, _ = conn.Exec(cctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		_ = conn.Close(cctx)
	})
	scoped := withSearchPath(t, dsn, schema)

	st, err := openPGStore(ctx, scoped)
	if err != nil {
		t.Fatalf("openPGStore: %v", err)
	}
	defer st.Close()

	// Migrations are idempotent.
	st2, err := openPGStore(ctx, scoped)
	if err != nil {
		t.Fatalf("second openPGStore: %v", err)
	}
	st2.Close()
	var versions []string
	rows, err := conn.Query(ctx, "SELECT version FROM "+pgx.Identifier{schema, "schema_migrations"}.Sanitize()+" ORDER BY version")
	if err != nil {
		t.Fatal(err)
	}
	versions, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(versions, ",") != "001_init" {
		t.Errorf("schema_migrations = %v", versions)
	}

	if err := st.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}

	// Store round trip.
	id, err := st.CreateRequest(ctx, QuoteRequest{
		Service: "Инкассация",
		Params:  map[string]string{"Частота": "ежедневно"},
		Name:    "Тест",
		Phone:   "+996555000111",
	})
	if err != nil || id <= 0 {
		t.Fatalf("CreateRequest: id=%d err=%v", id, err)
	}

	// Full HTTP flow against the real store.
	app := newTestApp(t, nil)
	app.SetStore(st)
	h := app.Handler()
	if body := strings.TrimSpace(get(h, "/api/status").Body.String()); body != `{"requests":true}` {
		t.Errorf("status = %s", body)
	}
	rec := postJSON(h, validPayload())
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body.String())
	}
	if got := decodeBody(t, rec)["id"]; got != float64(id+1) {
		t.Errorf("id = %v, want %d", got, id+1)
	}

	list, err := st.ListRequests(ctx, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("listed %d rows", len(list))
	}
	newest := list[0]
	if newest.ID != id+1 || newest.Service != "Личная охрана" || newest.Name != "Иван Петров" ||
		newest.Phone != "+996555123456" || newest.Params["Срок"] != "3 дня" ||
		newest.Source != "site" || newest.Status != "new" || newest.CreatedAt.IsZero() {
		t.Errorf("newest row: %+v", newest)
	}
	if list[1].Params["Частота"] != "ежедневно" || list[1].Comment != "" {
		t.Errorf("older row: %+v", list[1])
	}
}

// withSearchPath points a connection string at schema.
func withSearchPath(t *testing.T, dsn, schema string) string {
	t.Helper()
	if strings.Contains(dsn, "://") {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		return u.String()
	}
	return dsn + " search_path=" + schema
}
