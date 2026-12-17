package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/csv"
	"html/template"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Kyrgyzstan has used UTC+6 without DST since 2005; a fixed zone avoids
// depending on tzdata in the distroless image.
var bishkek = time.FixedZone("Asia/Bishkek", 6*60*60)

var adminTemplate = template.Must(template.New("admin").Parse(`<!doctype html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>Заявки — Шериф Плюс</title>
<style>
body{font:14px/1.45 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;margin:24px;color:#111;background:#fff}
h1{font-size:20px;margin:0 0 4px}
p.meta{color:#555;margin:0 0 16px}
table{border-collapse:collapse;width:100%}
th,td{border:1px solid #ddd;padding:6px 8px;text-align:left;vertical-align:top}
th{background:#f3f3f3;position:sticky;top:0}
tbody tr:nth-child(even) td{background:#fafafa}
td.text{white-space:pre-wrap;max-width:420px;overflow-wrap:anywhere}
td.nowrap{white-space:nowrap}
</style>
</head>
<body>
<h1>Заявки</h1>
<p class="meta">Показаны последние {{len .Rows}} (не более {{.Limit}}) · время Бишкека (UTC+6) · <a href="?format=csv">Скачать CSV</a></p>
{{if .Rows}}<table>
<thead><tr><th>#</th><th>Дата</th><th>Услуга</th><th>Параметры</th><th>Имя</th><th>Телефон</th><th>Комментарий</th><th>Источник</th><th>Статус</th></tr></thead>
<tbody>
{{range .Rows}}<tr><td>{{.ID}}</td><td class="nowrap">{{.Created}}</td><td>{{.Service}}</td><td class="text">{{.Params}}</td><td>{{.Name}}</td><td class="nowrap"><a href="{{.PhoneHref}}">{{.Phone}}</a></td><td class="text">{{.Comment}}</td><td>{{.Source}}</td><td>{{.Status}}</td></tr>
{{end}}</tbody>
</table>{{else}}<p>Заявок пока нет.</p>{{end}}
</body>
</html>
`))

type adminRow struct {
	ID        int64
	Created   string
	Service   string
	Params    string
	Name      string
	Phone     string
	PhoneHref template.URL
	Comment   string
	Source    string
	Status    string
}

func (a *App) handleAdmin(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	if h.Get("X-Robots-Tag") == "" { // preview mode already sets "noindex, nofollow"
		h.Set("X-Robots-Tag", "noindex")
	}

	key := rateLimitKey(clientIP(r, a.cfg.TrustProxy))
	if blocked, retry := a.adminFail.Blocked(key); blocked {
		h.Set("Retry-After", strconv.Itoa(retryAfterSeconds(retry)))
		http.Error(w, "429 too many failed login attempts", http.StatusTooManyRequests)
		return
	}
	if !a.adminAuthorized(r) {
		a.adminFail.Record(key)
		h.Set("WWW-Authenticate", `Basic realm="sherif", charset="UTF-8"`)
		http.Error(w, "401 unauthorized", http.StatusUnauthorized)
		return
	}

	st := a.getStore()
	if st == nil {
		http.Error(w, "503 database is not available", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), adminListTimeout)
	defer cancel()
	rows, err := st.ListRequests(ctx, adminQueryLimit)
	if err != nil {
		a.log.Error("admin: failed to list requests", "err", err.Error())
		http.Error(w, "503 database is not available", http.StatusServiceUnavailable)
		return
	}

	if r.URL.Query().Get("format") == "csv" {
		a.writeAdminCSV(w, rows)
		return
	}

	view := struct {
		Rows  []adminRow
		Limit int
	}{Limit: adminQueryLimit}
	for _, row := range rows {
		view.Rows = append(view.Rows, adminRow{
			ID:        row.ID,
			Created:   row.CreatedAt.In(bishkek).Format("2006-01-02 15:04"),
			Service:   row.Service,
			Params:    formatParams(row.Params, "\n"),
			Name:      row.Name,
			Phone:     row.Phone,
			PhoneHref: telHref(row.Phone),
			Comment:   row.Comment,
			Source:    row.Source,
			Status:    row.Status,
		})
	}
	var buf bytes.Buffer
	if err := adminTemplate.Execute(&buf, view); err != nil {
		a.log.Error("admin: template failed", "err", err.Error())
		http.Error(w, "500 internal server error", http.StatusInternalServerError)
		return
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(buf.Bytes())
}

// adminAuthorized checks HTTP Basic credentials in constant time. Comparing
// SHA-256 digests keeps the comparison independent of the input lengths.
func (a *App) adminAuthorized(r *http.Request) bool {
	user, pass, ok := r.BasicAuth()
	if !ok {
		return false
	}
	userHash := sha256.Sum256([]byte(user))
	passHash := sha256.Sum256([]byte(pass))
	userOK := subtle.ConstantTimeCompare(userHash[:], a.adminUserHash[:])
	passOK := subtle.ConstantTimeCompare(passHash[:], a.adminPassHash[:])
	return userOK&passOK == 1
}

func (a *App) writeAdminCSV(w http.ResponseWriter, rows []StoredRequest) {
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF") // BOM so that Excel detects UTF-8
	cw := csv.NewWriter(&buf)
	cw.UseCRLF = true
	_ = cw.Write([]string{"id", "created_at", "service", "params", "name", "phone", "comment", "source", "status"})
	for _, row := range rows {
		_ = cw.Write([]string{
			strconv.FormatInt(row.ID, 10),
			row.CreatedAt.In(bishkek).Format(time.RFC3339),
			csvSafe(row.Service),
			csvSafe(formatParams(row.Params, "; ")),
			csvSafe(row.Name),
			row.Phone, // only "+" and digits after validation
			csvSafe(row.Comment),
			csvSafe(row.Source),
			csvSafe(row.Status),
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		a.log.Error("admin: csv failed", "err", err.Error())
		http.Error(w, "500 internal server error", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="sherif-requests-`+time.Now().In(bishkek).Format("20060102")+`.csv"`)
	_, _ = w.Write(buf.Bytes())
}

// csvSafe neutralizes spreadsheet formula injection.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func formatParams(params map[string]string, sep string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+": "+params[k])
	}
	return strings.Join(parts, sep)
}

// telHref builds a tel: link. html/template would otherwise reject the
// non-http scheme; the value is restricted to "+" and digits.
func telHref(phone string) template.URL {
	for i, r := range phone {
		if !(r >= '0' && r <= '9') && !(r == '+' && i == 0) {
			return ""
		}
	}
	return template.URL("tel:" + phone)
}
