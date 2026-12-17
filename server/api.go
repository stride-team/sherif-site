package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxRequestBody   = 8 << 10
	maxParams        = 10
	maxParamRunes    = 60
	minNameRunes     = 2
	maxNameRunes     = 80
	minPhoneDigits   = 9
	maxPhoneDigits   = 15
	maxCommentRunes  = 500
	storeTimeout     = 5 * time.Second
	notifyTimeout    = 5 * time.Second
	adminQueryLimit  = 200
	adminListTimeout = 10 * time.Second
)

// Error codes returned in {"error": "<code>", "field": "<name>"}.
const (
	errRequired       = "required"
	errInvalid        = "invalid"
	errTooShort       = "too_short"
	errTooLong        = "too_long"
	errInvalidJSON    = "invalid_json"
	errTooLarge       = "too_large"
	errUnsupportedCT  = "unsupported_media_type"
	errForbiddenOrig  = "forbidden_origin"
	errRateLimited    = "rate_limited"
	errUnavailable    = "unavailable"
	errNotFound       = "not_found"
	errMethodNotAllow = "method_not_allowed"
)

var allowedServices = map[string]bool{
	"Личная охрана":    true,
	"Охрана имущества": true,
	"Инкассация":       true,
	"Другое":           true,
}

type apiError struct {
	Error string `json:"error"`
	Field string `json:"field,omitempty"`
}

// requestPayload is the JSON body of POST /api/requests.
type requestPayload struct {
	Service string            `json:"service"`
	Params  map[string]string `json:"params"`
	Name    string            `json:"name"`
	Phone   string            `json:"phone"`
	Comment string            `json:"comment"`
	Consent bool              `json:"consent"`
	Website string            `json:"website"` // honeypot
}

type validationError struct {
	Code  string
	Field string
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (a *App) handleCreateRequest(w http.ResponseWriter, r *http.Request) {
	if !a.originAllowed(r) {
		writeJSON(w, http.StatusForbidden, apiError{Error: errForbiddenOrig})
		return
	}
	if !isJSONContentType(r.Header.Get("Content-Type")) {
		writeJSON(w, http.StatusUnsupportedMediaType, apiError{Error: errUnsupportedCT})
		return
	}
	if ok, retry := a.limiter.Allow(rateLimitKey(clientIP(r, a.cfg.TrustProxy))); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds(retry)))
		writeJSON(w, http.StatusTooManyRequests, apiError{Error: errRateLimited})
		return
	}

	var p requestPayload
	if status, apiErr := decodeJSONBody(w, r, &p); apiErr != nil {
		writeJSON(w, status, apiErr)
		return
	}

	// Honeypot: pretend success and store nothing.
	if strings.TrimSpace(p.Website) != "" {
		a.log.Info("honeypot triggered; request discarded")
		writeJSON(w, http.StatusCreated, map[string]bool{"ok": true})
		return
	}

	req, verr := validateRequest(p)
	if verr != nil {
		writeJSON(w, http.StatusBadRequest, apiError{Error: verr.Code, Field: verr.Field})
		return
	}

	st := a.getStore()
	if st == nil {
		writeJSON(w, http.StatusServiceUnavailable, apiError{Error: errUnavailable})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), storeTimeout)
	defer cancel()
	id, err := st.CreateRequest(ctx, req)
	if err != nil {
		a.log.Error("failed to store request", "service", req.Service, "err", err.Error())
		a.status.invalidate()
		writeJSON(w, http.StatusServiceUnavailable, apiError{Error: errUnavailable})
		return
	}
	a.log.Info("request stored", "request_id", id, "service", req.Service)
	a.notifyAsync(id, req)
	writeJSON(w, http.StatusCreated, struct {
		OK bool  `json:"ok"`
		ID int64 `json:"id"`
	}{OK: true, ID: id})
}

// decodeJSONBody reads a single JSON object of at most maxRequestBody bytes.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) (int, *apiError) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	dec := json.NewDecoder(r.Body)
	err := dec.Decode(dst)
	if err == nil {
		// Reject trailing data after the object.
		if err = dec.Decode(&struct{}{}); errors.Is(err, io.EOF) {
			return 0, nil
		}
		if err == nil {
			return http.StatusBadRequest, &apiError{Error: errInvalidJSON}
		}
	}
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return http.StatusRequestEntityTooLarge, &apiError{Error: errTooLarge}
	}
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) && typeErr.Field != "" {
		field, _, _ := strings.Cut(typeErr.Field, ".")
		return http.StatusBadRequest, &apiError{Error: errInvalid, Field: field}
	}
	return http.StatusBadRequest, &apiError{Error: errInvalidJSON}
}

// validateRequest checks and normalizes a payload. It returns the first error.
func validateRequest(p requestPayload) (QuoteRequest, *validationError) {
	var q QuoteRequest

	q.Service = strings.TrimSpace(p.Service)
	if q.Service == "" {
		return q, &validationError{errRequired, "service"}
	}
	if !allowedServices[q.Service] {
		return q, &validationError{errInvalid, "service"}
	}

	if len(p.Params) > maxParams {
		return q, &validationError{errInvalid, "params"}
	}
	q.Params = make(map[string]string, len(p.Params))
	for k, v := range p.Params {
		k, v = cleanLine(k), cleanLine(v)
		if k == "" || utf8.RuneCountInString(k) > maxParamRunes || utf8.RuneCountInString(v) > maxParamRunes {
			return q, &validationError{errInvalid, "params"}
		}
		if v != "" {
			q.Params[k] = v
		}
	}

	q.Name = cleanLine(p.Name)
	switch n := utf8.RuneCountInString(q.Name); {
	case n == 0:
		return q, &validationError{errRequired, "name"}
	case n < minNameRunes:
		return q, &validationError{errTooShort, "name"}
	case n > maxNameRunes:
		return q, &validationError{errTooLong, "name"}
	}

	if strings.TrimSpace(p.Phone) == "" {
		return q, &validationError{errRequired, "phone"}
	}
	phone, digits := normalizePhone(p.Phone)
	if digits < minPhoneDigits || digits > maxPhoneDigits {
		return q, &validationError{errInvalid, "phone"}
	}
	q.Phone = phone

	q.Comment = cleanText(p.Comment)
	if utf8.RuneCountInString(q.Comment) > maxCommentRunes {
		return q, &validationError{errTooLong, "comment"}
	}

	if !p.Consent {
		return q, &validationError{errRequired, "consent"}
	}
	return q, nil
}

// normalizePhone keeps ASCII digits and a leading "+".
func normalizePhone(raw string) (phone string, digits int) {
	s := strings.TrimSpace(raw)
	var b strings.Builder
	if strings.HasPrefix(s, "+") {
		b.WriteByte('+')
	}
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
			digits++
		}
	}
	return b.String(), digits
}

// cleanLine drops invisible formatting characters and collapses whitespace
// and control characters into single spaces.
func cleanLine(s string) string {
	s = strings.Map(dropFormatChars, s)
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
}

// cleanText is like cleanLine but keeps line breaks (for comments).
func cleanText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return dropFormatChars(r)
	}, s)
	return strings.TrimSpace(s)
}

func dropFormatChars(r rune) rune {
	if unicode.Is(unicode.Cf, r) {
		return -1
	}
	return r
}

func isJSONContentType(v string) bool {
	mt, _, err := mime.ParseMediaType(v)
	return err == nil && mt == "application/json"
}

// originAllowed accepts requests without an Origin header, and requests whose
// Origin host equals the request Host or the PUBLIC_SITE_URL host.
func (a *App) originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Host)
	if host == strings.ToLower(r.Host) {
		return true
	}
	pub := a.cfg.publicHost()
	return pub != "" && host == pub
}

// clientIP returns the client address. With trustProxy it prefers X-Real-IP,
// then the right-most X-Forwarded-For entry (the one added by our proxy),
// then RemoteAddr.
func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if addr, ok := parseIP(r.Header.Get("X-Real-IP")); ok {
			return addr.String()
		}
		if vals := r.Header.Values("X-Forwarded-For"); len(vals) > 0 {
			parts := strings.Split(vals[len(vals)-1], ",")
			if addr, ok := parseIP(parts[len(parts)-1]); ok {
				return addr.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if addr, ok := parseIP(host); ok {
		return addr.String()
	}
	return host
}

func parseIP(s string) (netip.Addr, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return netip.Addr{}, false
	}
	if addr, err := netip.ParseAddr(s); err == nil {
		return addr.Unmap(), true
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap(), true
	}
	return netip.Addr{}, false
}

// rateLimitKey groups IPv6 clients by /64, since a single client usually
// controls a whole /64.
func rateLimitKey(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if addr.Is6() {
		if p, err := addr.Prefix(64); err == nil {
			return p.String()
		}
	}
	return addr.String()
}

func retryAfterSeconds(d time.Duration) int {
	s := int(math.Ceil(d.Seconds()))
	if s < 1 {
		s = 1
	}
	return s
}

// notifyAsync sends a best-effort notification without blocking the response.
func (a *App) notifyAsync(id int64, req QuoteRequest) {
	if a.notifier == nil {
		return
	}
	a.bg.Add(1)
	go func() {
		defer a.bg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
		defer cancel()
		if err := a.notifier.NotifyRequest(ctx, id, req); err != nil {
			a.log.Warn("notification failed", "request_id", id, "err", err.Error())
			return
		}
		a.log.Info("notification sent", "request_id", id)
	}()
}
