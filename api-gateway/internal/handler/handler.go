package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"vyshbuild/api-gateway/internal/client"
	"vyshbuild/api-gateway/internal/service"
)

const maxUploadBytes = 20 << 20 // 20 МБ

type Handler struct {
	svc      *service.Service
	storing  *client.Client
	analysis *client.Client
}

func New(svc *service.Service, storing, analysis *client.Client) http.Handler {
	h := &Handler{svc: svc, storing: storing, analysis: analysis}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /submissions", h.submit)
	mux.HandleFunc("GET /files/{artifact_id}", h.fileMetadata)
	mux.HandleFunc("GET /files/{artifact_id}/content", h.fileContent)
	mux.HandleFunc("GET /reports/{report_id}", h.report)
	mux.HandleFunc("GET /reports/{report_id}/view", h.reportView)
	mux.HandleFunc("GET /assignments/{assignment_id}/reports", h.assignmentReports)
	mux.HandleFunc("GET /assignments/{assignment_id}/reports/view", h.assignmentReportView)
	mux.HandleFunc("GET /health", h.health)

	return cors(mux)
}

func (h *Handler) submit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)

	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", "размер файла не должен превышать 20 МБ")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_multipart", "не удалось разобрать multipart/form-data")
		return
	}

	studentName := strings.TrimSpace(r.FormValue("student_name"))
	assignmentID := strings.TrimSpace(r.FormValue("assignment_id"))
	if studentName == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "поле student_name обязательно")
		return
	}
	if assignmentID == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "поле assignment_id обязательно")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", "поле file обязательно")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read_error", "не удалось прочитать загруженный файл")
		return
	}
	if len(data) > maxUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", "размер файла не должен превышать 20 МБ")
		return
	}

	result, err := h.svc.Submit(r.Context(), studentName, assignmentID, sanitizeFileName(header.Filename), data)
	if err != nil {
		h.writeSubmitError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, submissionResponse{
		Submission:    result.Submission,
		Report:        result.Report,
		ReportViewURL: "/reports/" + result.Report.ReportID + "/view",
	})
}

func (h *Handler) writeSubmitError(w http.ResponseWriter, err error) {
	var orchErr *service.OrchestrationError
	if !errors.As(err, &orchErr) {
		log.Printf("submit: %v", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "не удалось обработать сдачу")
		return
	}

	if orchErr.Service == "file-analysis-service" && orchErr.Submission != nil {
		sub := orchErr.Submission
		if statusCode(orchErr.Err) == http.StatusNotFound {
			writeJSON(w, http.StatusNotFound, errorResponse{
				Error:        "artifact_not_found",
				Service:      "file-storing-service",
				Message:      "файл не найден в file-storing-service",
				SubmissionID: sub.SubmissionID,
				ArtifactID:   sub.ArtifactID,
			})
			return
		}

		writeJSON(w, http.StatusServiceUnavailable, errorResponse{
			Error:        "service_unavailable",
			Service:      "file-analysis-service",
			Message:      "сервис анализа временно недоступен",
			SubmissionID: sub.SubmissionID,
			ArtifactID:   sub.ArtifactID,
		})
		return
	}

	log.Printf("storing service error: %v", orchErr.Err)
	writeJSON(w, http.StatusServiceUnavailable, errorResponse{
		Error:   "service_unavailable",
		Service: "file-storing-service",
		Message: "сервис хранения файлов временно недоступен",
	})
}

func (h *Handler) fileMetadata(w http.ResponseWriter, r *http.Request) {
	artifactID := r.PathValue("artifact_id")
	h.proxy(w, r, "file-storing-service", h.storing, "/files/"+url.PathEscape(artifactID))
}

func (h *Handler) fileContent(w http.ResponseWriter, r *http.Request) {
	artifactID := r.PathValue("artifact_id")
	h.proxy(w, r, "file-storing-service", h.storing, "/files/"+url.PathEscape(artifactID)+"/content")
}

func (h *Handler) report(w http.ResponseWriter, r *http.Request) {
	reportID := r.PathValue("report_id")
	h.proxy(w, r, "file-analysis-service", h.analysis, "/reports/"+url.PathEscape(reportID))
}

func (h *Handler) reportView(w http.ResponseWriter, r *http.Request) {
	reportID := r.PathValue("report_id")
	h.proxy(w, r, "file-analysis-service", h.analysis, "/reports/"+url.PathEscape(reportID)+"/view")
}

func (h *Handler) assignmentReports(w http.ResponseWriter, r *http.Request) {
	assignmentID := r.PathValue("assignment_id")
	h.proxy(w, r, "file-analysis-service", h.analysis, "/assignments/"+url.PathEscape(assignmentID)+"/reports")
}

func (h *Handler) assignmentReportView(w http.ResponseWriter, r *http.Request) {
	assignmentID := r.PathValue("assignment_id")
	h.proxy(w, r, "file-analysis-service", h.analysis, "/assignments/"+url.PathEscape(assignmentID)+"/reports/view")
}

// proxy передаёт ответ внутреннего сервиса без разбора тела. Так работают
// и JSON, и сырые байты файла, и HTML-страницы.
func (h *Handler) proxy(w http.ResponseWriter, r *http.Request, serviceName string, upstream *client.Client, upstreamPath string) {
	if r.URL.RawQuery != "" {
		upstreamPath += "?" + r.URL.RawQuery
	}

	resp, err := upstream.Get(r.Context(), upstreamPath)
	if err != nil {
		log.Printf("proxy %s: %v", upstreamPath, err)
		writeServiceUnavailable(w, serviceName)
		return
	}
	defer resp.Body.Close()

	if contentType := resp.Header.Get("Content-Type"); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	if disposition := resp.Header.Get("Content-Disposition"); disposition != "" {
		w.Header().Set("Content-Disposition", disposition)
	}
	if length := resp.Header.Get("Content-Length"); length != "" {
		w.Header().Set("Content-Length", length)
	}

	w.WriteHeader(resp.StatusCode)
	if _, err := io.Copy(w, resp.Body); err != nil {
		log.Printf("proxy body %s: %v", upstreamPath, err)
	}
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	storingStatus := "unavailable"
	analysisStatus := "unavailable"

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		storingStatus = checkHealth(ctx, h.storing)
	}()
	go func() {
		defer wg.Done()
		analysisStatus = checkHealth(ctx, h.analysis)
	}()
	wg.Wait()

	status := "ok"
	code := http.StatusOK
	if storingStatus != "ok" || analysisStatus != "ok" {
		status = "degraded"
		code = http.StatusServiceUnavailable
	}

	writeJSON(w, code, healthResponse{
		Status: status,
		Services: map[string]string{
			"file-storing-service":  storingStatus,
			"file-analysis-service": analysisStatus,
		},
	})
}

func checkHealth(ctx context.Context, upstream *client.Client) string {
	resp, err := upstream.Get(ctx, "/health")
	if err != nil {
		return "unavailable"
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "unavailable"
	}
	return "ok"
}

func sanitizeFileName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(name)
	if name == "" || name == "." || name == "/" {
		return "file"
	}
	return name
}

func statusCode(err error) int {
	var httpErr *client.HTTPError
	if errors.As(err, &httpErr) {
		return httpErr.StatusCode
	}
	return 0
}

func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type submissionResponse struct {
	Submission    *client.Submission `json:"submission"`
	Report        *client.Report     `json:"report"`
	ReportViewURL string             `json:"report_view_url"`
}

type healthResponse struct {
	Status   string            `json:"status"`
	Services map[string]string `json:"services"`
}

type errorResponse struct {
	Error        string `json:"error"`
	Service      string `json:"service,omitempty"`
	Message      string `json:"message"`
	SubmissionID string `json:"submission_id,omitempty"`
	ArtifactID   string `json:"artifact_id,omitempty"`
}

func writeServiceUnavailable(w http.ResponseWriter, serviceName string) {
	message := "сервис временно недоступен"
	switch serviceName {
	case "file-storing-service":
		message = "сервис хранения файлов временно недоступен"
	case "file-analysis-service":
		message = "сервис анализа временно недоступен"
	}
	writeJSON(w, http.StatusServiceUnavailable, errorResponse{
		Error:   "service_unavailable",
		Service: serviceName,
		Message: message,
	})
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
