package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strings"

	"vyshbuild/file-analysis-service/internal/service"
	"vyshbuild/file-analysis-service/internal/storage"
)

const maxJSONBody = 1 << 20

type Handler struct {
	svc            *service.Service
	reportTmpl     *template.Template
	assignmentTmpl *template.Template
}

func New(svc *service.Service) http.Handler {
	h := &Handler{svc: svc}
	h.reportTmpl, h.assignmentTmpl = newTemplates()

	mux := http.NewServeMux()
	mux.HandleFunc("POST /analyze", h.analyze)
	mux.HandleFunc("GET /reports/{report_id}", h.reportJSON)
	mux.HandleFunc("GET /reports/{report_id}/view", h.reportView)
	mux.HandleFunc("GET /assignments/{assignment_id}/reports", h.assignmentJSON)
	mux.HandleFunc("GET /assignments/{assignment_id}/reports/view", h.assignmentView)
	mux.HandleFunc("GET /health", h.health)
	return mux
}

func (h *Handler) analyze(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)

	var input service.AnalyzeInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "не удалось разобрать JSON")
		return
	}

	input.SubmissionID = strings.TrimSpace(input.SubmissionID)
	input.ArtifactID = strings.TrimSpace(input.ArtifactID)
	if input.SubmissionID == "" || input.ArtifactID == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "поля submission_id и artifact_id обязательны")
		return
	}

	report, err := h.svc.Analyze(r.Context(), input)
	switch {
	case errors.Is(err, service.ErrArtifactNotFound):
		writeError(w, http.StatusNotFound, "artifact_not_found", "файл не найден в file-storing-service")
		return
	case errors.Is(err, service.ErrStoringUnavailable):
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{
			Error:   "service_unavailable",
			Service: "file-storing-service",
			Message: "сервис хранения файлов временно недоступен",
		})
		return
	case err != nil:
		log.Printf("analyze: %v", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "не удалось сохранить отчёт")
		return
	}

	writeJSON(w, http.StatusCreated, report)
}

func (h *Handler) reportJSON(w http.ResponseWriter, r *http.Request) {
	report, err := h.svc.Get(r.PathValue("report_id"))
	if errors.Is(err, service.ErrReportNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "отчёт не найден")
		return
	}
	if err != nil {
		log.Printf("get report: %v", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "не удалось прочитать отчёт")
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *Handler) reportView(w http.ResponseWriter, r *http.Request) {
	report, err := h.svc.Get(r.PathValue("report_id"))
	if errors.Is(err, service.ErrReportNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "отчёт не найден")
		return
	}
	if err != nil {
		log.Printf("get report: %v", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "не удалось прочитать отчёт")
		return
	}
	render(w, h.reportTmpl, report)
}

func (h *Handler) assignmentJSON(w http.ResponseWriter, r *http.Request) {
	assignmentID := r.PathValue("assignment_id")
	reports := h.svc.ByAssignment(assignmentID)
	if reports == nil {
		reports = make([]storage.Report, 0)
	}

	passed := 0
	for _, report := range reports {
		if report.Passed {
			passed++
		}
	}

	writeJSON(w, http.StatusOK, assignmentSummary{
		AssignmentID: assignmentID,
		Total:        len(reports),
		PassedCount:  passed,
		FailedCount:  len(reports) - passed,
		Reports:      reports,
	})
}

func (h *Handler) assignmentView(w http.ResponseWriter, r *http.Request) {
	assignmentID := r.PathValue("assignment_id")
	reports := h.svc.ByAssignment(assignmentID)
	if reports == nil {
		reports = make([]storage.Report, 0)
	}

	passed := 0
	for _, report := range reports {
		if report.Passed {
			passed++
		}
	}

	render(w, h.assignmentTmpl, assignmentPageData{
		AssignmentID: assignmentID,
		Total:        len(reports),
		PassedCount:  passed,
		FailedCount:  len(reports) - passed,
		Reports:      reports,
	})
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "file-analysis-service",
	})
}

type assignmentSummary struct {
	AssignmentID string           `json:"assignment_id"`
	Total        int              `json:"total"`
	PassedCount  int              `json:"passed_count"`
	FailedCount  int              `json:"failed_count"`
	Reports      []storage.Report `json:"reports"`
}

type assignmentPageData struct {
	AssignmentID string
	Total        int
	PassedCount  int
	FailedCount  int
	Reports      []storage.Report
}

type errorResponse struct {
	Error   string `json:"error"`
	Service string `json:"service,omitempty"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorResponse{Error: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("encode response: %v", err)
	}
}

func render(w http.ResponseWriter, tmpl *template.Template, data any) {
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		log.Printf("render template: %v", err)
		writeError(w, http.StatusInternalServerError, "template_error", "не удалось отрисовать страницу")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if _, err := buf.WriteTo(w); err != nil {
		log.Printf("write html: %v", err)
	}
}

func newTemplates() (*template.Template, *template.Template) {
	base := template.New("base").Funcs(template.FuncMap{
		"size": formatSize,
	})
	template.Must(base.New("style").Parse(styleTag))

	report := template.Must(base.New("report").Parse(reportPage))
	assignment := template.Must(base.New("assignment").Parse(assignmentPage))
	return report, assignment
}

func formatSize(size int64) string {
	switch {
	case size < 1024:
		return fmt.Sprintf("%d Б", size)
	case size < 1024*1024:
		return fmt.Sprintf("%.1f КБ", float64(size)/1024)
	default:
		return fmt.Sprintf("%.1f МБ", float64(size)/(1024*1024))
	}
}

const styleTag = `<style>
:root { color-scheme: light; }
* { box-sizing: border-box; }
body {
  margin: 0;
  background: #f3f5f7;
  color: #1b2430;
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Arial, sans-serif;
}
main { max-width: 960px; margin: 40px auto; padding: 0 20px 40px; }
.card {
  background: #fff;
  border: 1px solid #dfe4ea;
  border-radius: 12px;
  padding: 28px;
  box-shadow: 0 8px 24px rgba(20, 30, 45, .06);
}
.top { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
h1 { font-size: 24px; margin: 0; }
h2 { font-size: 18px; margin: 28px 0 12px; }
.badge {
  display: inline-block;
  padding: 4px 12px;
  border-radius: 999px;
  font-weight: 700;
  font-size: 13px;
  letter-spacing: .04em;
}
.badge.ok { background: #e5f7ec; color: #17703a; border: 1px solid #b7e4c7; }
.badge.bad { background: #fdecec; color: #a12626; border: 1px solid #f3c0c0; }
.muted { color: #6b7684; margin: 6px 0 0; }
.meta {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: 16px;
  margin: 24px 0;
}
.meta div {
  background: #f8fafb;
  border: 1px solid #e5e9ee;
  border-radius: 8px;
  padding: 12px 14px;
}
.meta span {
  display: block;
  font-size: 12px;
  text-transform: uppercase;
  letter-spacing: .06em;
  color: #7b8694;
  margin-bottom: 4px;
}
table { width: 100%; border-collapse: collapse; }
th, td {
  text-align: left;
  padding: 10px 12px;
  border-bottom: 1px solid #e5e9ee;
  vertical-align: top;
  font-size: 14px;
}
th {
  background: #f8fafb;
  font-size: 12px;
  text-transform: uppercase;
  letter-spacing: .05em;
  color: #697483;
}
.chip { padding: 2px 8px; border-radius: 6px; font-size: 12px; font-weight: 700; }
.chip.ok { background: #e5f7ec; color: #17703a; }
.chip.bad { background: #fdecec; color: #a12626; }
pre.log {
  background: #151b23;
  color: #d7e2ee;
  border-radius: 8px;
  padding: 16px;
  overflow-x: auto;
  font: 13px/1.6 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}
nav { margin-top: 24px; font-size: 14px; }
a { color: #1a5fb4; }
.counts { display: flex; gap: 12px; flex-wrap: wrap; margin: 20px 0; }
.count {
  background: #f8fafb;
  border: 1px solid #e5e9ee;
  border-radius: 8px;
  padding: 10px 16px;
}
.count strong { display: block; font-size: 22px; }
.empty { color: #6b7684; padding: 20px 0; }
</style>`

const reportPage = `<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>ВышBuild · отчёт {{.ReportID}}</title>
{{template "style" .}}
</head>
<body>
<main>
<div class="card">
<div class="top">
<span class="badge {{if eq .Status "SUCCESS"}}ok{{else}}bad{{end}}">{{.Status}}</span>
<h1>Карточка сборки</h1>
</div>
<p class="muted">Отчёт {{.ReportID}} · {{.CreatedAt}}</p>

<div class="meta">
<div><span>Студент</span><strong>{{.StudentName}}</strong></div>
<div><span>Задание</span><strong>{{.AssignmentID}}</strong></div>
<div><span>Файл</span><strong>{{.FileName}}</strong></div>
<div><span>Размер</span><strong>{{size .SizeBytes}}</strong></div>
<div><span>Итог</span><strong>{{.Summary}}</strong></div>
</div>

<h2>Проверки</h2>
<table>
<thead><tr><th>Проверка</th><th>Результат</th><th>Детали</th></tr></thead>
<tbody>
{{range .Checks}}
<tr>
<td>{{.Name}}</td>
<td>{{if .Passed}}<span class="chip ok">OK</span>{{else}}<span class="chip bad">FAIL</span>{{end}}</td>
<td>{{.Details}}</td>
</tr>
{{end}}
</tbody>
</table>

<h2>Build log</h2>
<pre class="log">{{range .Logs}}{{.}}
{{end}}</pre>

<nav><a href="/assignments/{{.AssignmentID}}/reports/view">Все сдачи по заданию</a></nav>
</div>
</main>
</body>
</html>
`

const assignmentPage = `<!DOCTYPE html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>ВышBuild · {{.AssignmentID}}</title>
{{template "style" .}}
</head>
<body>
<main>
<div class="card">
<h1>Сдачи по заданию {{.AssignmentID}}</h1>
<div class="counts">
<div class="count"><span>Всего</span><strong>{{.Total}}</strong></div>
<div class="count"><span>Успешно</span><strong>{{.PassedCount}}</strong></div>
<div class="count"><span>Провалено</span><strong>{{.FailedCount}}</strong></div>
</div>

{{if .Reports}}
<table>
<thead>
<tr><th>Студент</th><th>Файл</th><th>Размер</th><th>Статус</th><th>Итог</th><th>Создан</th></tr>
</thead>
<tbody>
{{range .Reports}}
<tr>
<td><a href="/reports/{{.ReportID}}/view">{{.StudentName}}</a></td>
<td>{{.FileName}}</td>
<td>{{size .SizeBytes}}</td>
<td><span class="chip {{if eq .Status "SUCCESS"}}ok{{else}}bad{{end}}">{{.Status}}</span></td>
<td>{{.Summary}}</td>
<td>{{.CreatedAt}}</td>
</tr>
{{end}}
</tbody>
</table>
{{else}}
<p class="empty">По этому заданию пока нет сдач.</p>
{{end}}
</div>
</main>
</body>
</html>
`
