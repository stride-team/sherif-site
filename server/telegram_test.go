package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testBotToken = "123456:SECRET-BOT-TOKEN"

func sampleRequest() QuoteRequest {
	return QuoteRequest{
		Service: "Охрана имущества",
		Params:  map[string]string{"Объект": "склад", "Площадь": "500 м²"},
		Name:    "Айбек",
		Phone:   "+996555123456",
		Comment: "Позвоните после 18:00",
	}
}

func TestFormatTelegramMessage(t *testing.T) {
	msg := formatTelegramMessage(42, sampleRequest())
	want := "Новая заявка #42\n" +
		"Услуга: Охрана имущества\n" +
		"Параметры:\n" +
		"  • Объект: склад\n" +
		"  • Площадь: 500 м²\n" +
		"Имя: Айбек\n" +
		"Телефон: +996555123456\n" +
		"Комментарий: Позвоните после 18:00"
	if msg != want {
		t.Errorf("message:\n%s\nwant:\n%s", msg, want)
	}

	short := formatTelegramMessage(1, QuoteRequest{Service: "Инкассация", Name: "Ая", Phone: "+996555000000"})
	if strings.Contains(short, "Параметры") || strings.Contains(short, "Комментарий") {
		t.Errorf("empty sections rendered: %q", short)
	}
}

func TestTelegramNotifier(t *testing.T) {
	type sent struct {
		path string
		body map[string]any
	}
	got := make(chan sent, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		got <- sent{r.URL.Path, body}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	n := newTelegramNotifier(testBotToken, "-100123")
	n.apiBase = srv.URL
	if err := n.NotifyRequest(context.Background(), 7, sampleRequest()); err != nil {
		t.Fatal(err)
	}
	s := <-got
	if s.path != "/bot"+testBotToken+"/sendMessage" {
		t.Errorf("path = %q", s.path)
	}
	if s.body["chat_id"] != "-100123" || !strings.Contains(s.body["text"].(string), "Новая заявка #7") {
		t.Errorf("body = %v", s.body)
	}
	if _, ok := s.body["parse_mode"]; ok {
		t.Error("message must be plain text")
	}
}

func TestTelegramErrorsAreRedacted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"ok":false}`, http.StatusUnauthorized)
	}))
	n := newTelegramNotifier(testBotToken, "1")
	n.apiBase = srv.URL
	err := n.NotifyRequest(context.Background(), 1, sampleRequest())
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v", err)
	}
	srv.Close()

	// Connection failure: url.Error would normally include the full URL.
	err = n.NotifyRequest(context.Background(), 1, sampleRequest())
	if err == nil {
		t.Fatal("expected error")
	}
	// Timeout.
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	defer close(release) // runs before slow.Close
	n.apiBase = slow.URL
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err2 := n.NotifyRequest(ctx, 1, sampleRequest())
	if err2 == nil {
		t.Fatal("expected timeout error")
	}

	for _, e := range []error{err, err2} {
		msg := e.Error()
		for _, secret := range []string{"SECRET-BOT-TOKEN", "Айбек", "996555123456"} {
			if strings.Contains(msg, secret) {
				t.Errorf("error leaks %q: %s", secret, msg)
			}
		}
	}
}
