package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Notifier delivers a notification about a newly stored request.
type Notifier interface {
	NotifyRequest(ctx context.Context, id int64, req QuoteRequest) error
}

type telegramNotifier struct {
	apiBase string
	token   string
	chatID  string
	client  *http.Client
}

func newTelegramNotifier(token, chatID string) *telegramNotifier {
	return &telegramNotifier{
		apiBase: "https://api.telegram.org",
		token:   token,
		chatID:  chatID,
		client:  &http.Client{Timeout: notifyTimeout},
	}
}

// NotifyRequest sends a plain-text message via the Bot API. Returned errors
// never contain the bot token or the request's personal data.
func (t *telegramNotifier) NotifyRequest(ctx context.Context, id int64, req QuoteRequest) error {
	body, err := json.Marshal(map[string]any{
		"chat_id":              t.chatID,
		"text":                 formatTelegramMessage(id, req),
		"link_preview_options": map[string]bool{"is_disabled": true},
	})
	if err != nil {
		return err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, t.apiBase+"/bot"+t.token+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return errors.New("telegram: cannot build request")
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := t.client.Do(httpReq)
	if err != nil {
		return t.redact(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("telegram: unexpected status %d", resp.StatusCode)
	}
	return nil
}

// redact strips the request URL (which contains the bot token) from errors.
func (t *telegramNotifier) redact(err error) error {
	msg := err.Error()
	var uerr *url.Error
	if errors.As(err, &uerr) {
		msg = uerr.Op + ": " + uerr.Err.Error()
	}
	if t.token != "" {
		msg = strings.ReplaceAll(msg, t.token, "<redacted>")
	}
	return errors.New("telegram: " + msg)
}

func formatTelegramMessage(id int64, req QuoteRequest) string {
	var b strings.Builder
	b.WriteString("Новая заявка #" + strconv.FormatInt(id, 10) + "\n")
	b.WriteString("Услуга: " + req.Service + "\n")
	if len(req.Params) > 0 {
		b.WriteString("Параметры:\n")
		keys := make([]string, 0, len(req.Params))
		for k := range req.Params {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteString("  • " + k + ": " + req.Params[k] + "\n")
		}
	}
	b.WriteString("Имя: " + req.Name + "\n")
	b.WriteString("Телефон: " + req.Phone + "\n")
	if req.Comment != "" {
		b.WriteString("Комментарий: " + req.Comment + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
