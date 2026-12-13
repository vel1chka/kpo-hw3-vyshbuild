package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"vyshbuild/api-gateway/internal/client"
	"vyshbuild/api-gateway/internal/service"
)

func newGateway(storingURL, analysisURL string) http.Handler {
	storing := client.New(storingURL)
	analysis := client.New(analysisURL)
	return New(service.New(storing, analysis), storing, analysis)
}

func newStoringServer(t *testing.T) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeTestJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /files", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeTestJSON(w, http.StatusBadRequest, map[string]string{"error": "bad multipart"})
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			writeTestJSON(w, http.StatusBadRequest, map[string]string{"error": "no file"})
			return
		}
		defer file.Close()
		data, _ := io.ReadAll(file)

		writeTestJSON(w, http.StatusCreated, map[string]any{
			"submission_id": "submission-1",
			"artifact_id":   "artifact-1",
			"student_name":  r.FormValue("student_name"),
			"assignment_id": r.FormValue("assignment_id"),
			"file_name":     header.Filename,
			"size_bytes":    len(data),
			"uploaded_at":   "2026-01-01T00:00:00Z",
		})
	})
	mux.HandleFunc("GET /files/{artifact_id}", func(w http.ResponseWriter, r *http.Request) {
		writeTestJSON(w, http.StatusOK, map[string]string{"artifact_id": r.PathValue("artifact_id")})
	})
	mux.HandleFunc("GET /files/{artifact_id}/content", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="main.go"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("raw file bytes"))
	})

	return httptest.NewServer(mux)
}

func newAnalysisServer(t *testing.T) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeTestJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /analyze", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			SubmissionID string `json:"submission_id"`
			ArtifactID   string `json:"artifact_id"`
			StudentName  string `json:"student_name"`
			AssignmentID string `json:"assignment_id"`
			FileName     string `json:"file_name"`
			SizeBytes    int64  `json:"size_bytes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeTestJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json"})
			return
		}
		if input.SubmissionID != "submission-1" || input.ArtifactID != "artifact-1" {
			writeTestJSON(w, http.StatusBadRequest, map[string]string{"error": "unexpected ids"})
			return
		}

		writeTestJSON(w, http.StatusCreated, map[string]any{
			"report_id":     "report-1",
			"submission_id": input.SubmissionID,
			"artifact_id":   input.ArtifactID,
			"student_name":  input.StudentName,
			"assignment_id": input.AssignmentID,
			"file_name":     input.FileName,
			"size_bytes":    input.SizeBytes,
			"status":        "SUCCESS",
			"passed":        true,
			"summary":       "Архив похож на собираемый проект",
			"checks": []map[string]any{
				{"name": "Размер файла", "passed": true, "details": "23 байт"},
			},
			"logs":       []string{"[INFO] старт", "[OK] готово"},
			"created_at": "2026-01-01T00:00:00Z",
		})
	})

	return httptest.NewServer(mux)
}

func writeTestJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func submissionRequest(t *testing.T, student, assignment, fileName string, data []byte, withFile bool) *http.Request {
	t.Helper()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if student != "" {
		_ = writer.WriteField("student_name", student)
	}
	if assignment != "" {
		_ = writer.WriteField("assignment_id", assignment)
	}
	if withFile {
		part, err := writer.CreateFormFile("file", fileName)
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatalf("write file: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/submissions", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func TestSubmitEndToEnd(t *testing.T) {
	storing := newStoringServer(t)
	defer storing.Close()
	analysis := newAnalysisServer(t)
	defer analysis.Close()

	h := newGateway(storing.URL, analysis.URL)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, submissionRequest(t, "Иван", "ДЗ-1", "main.go", []byte("package main\n\nfunc main() {}\n"), true))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	var response submissionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Submission == nil || response.Report == nil {
		t.Fatalf("submission and report must be set: %+v", response)
	}
	if response.Submission.ArtifactID != "artifact-1" || response.Report.ReportID != "report-1" {
		t.Fatalf("unexpected ids: %+v", response)
	}
	if response.ReportViewURL != "/reports/report-1/view" {
		t.Fatalf("unexpected view url: %s", response.ReportViewURL)
	}
	if response.Report.Status != "SUCCESS" || !response.Report.Passed {
		t.Fatalf("unexpected report: %+v", response.Report)
	}
}

func TestSubmitValidation(t *testing.T) {
	storing := newStoringServer(t)
	defer storing.Close()
	analysis := newAnalysisServer(t)
	defer analysis.Close()

	h := newGateway(storing.URL, analysis.URL)

	tests := []struct {
		name string
		req  *http.Request
	}{
		{"empty student", submissionRequest(t, "", "ДЗ-1", "main.go", []byte("x"), true)},
		{"empty assignment", submissionRequest(t, "Иван", "", "main.go", []byte("x"), true)},
		{"no file", submissionRequest(t, "Иван", "ДЗ-1", "", nil, false)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, tc.req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestStoringUnavailable(t *testing.T) {
	storing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	storingURL := storing.URL
	storing.Close()

	analysis := newAnalysisServer(t)
	defer analysis.Close()

	h := newGateway(storingURL, analysis.URL)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, submissionRequest(t, "Иван", "ДЗ-1", "main.go", []byte("x"), true))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}

	var payload errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if payload.Error != "service_unavailable" || payload.Service != "file-storing-service" {
		t.Fatalf("unexpected error: %+v", payload)
	}
	if payload.SubmissionID != "" || payload.ArtifactID != "" {
		t.Fatalf("no ids expected when storing failed: %+v", payload)
	}
}

func TestAnalysisUnavailableKeepsArtifactID(t *testing.T) {
	storing := newStoringServer(t)
	defer storing.Close()

	analysis := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	analysisURL := analysis.URL
	analysis.Close()

	h := newGateway(storing.URL, analysisURL)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, submissionRequest(t, "Иван", "ДЗ-1", "main.go", []byte("x"), true))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}

	var payload errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if payload.Service != "file-analysis-service" || payload.Error != "service_unavailable" {
		t.Fatalf("unexpected error: %+v", payload)
	}
	if payload.SubmissionID != "submission-1" || payload.ArtifactID != "artifact-1" {
		t.Fatalf("ids of the saved file must be present: %+v", payload)
	}
}

func TestProxyContentAndCORS(t *testing.T) {
	storing := newStoringServer(t)
	defer storing.Close()
	analysis := newAnalysisServer(t)
	defer analysis.Close()

	h := newGateway(storing.URL, analysis.URL)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/files/artifact-1/content", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/octet-stream" {
		t.Fatalf("unexpected content type: %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "main.go") {
		t.Fatalf("unexpected disposition: %q", cd)
	}
	if rec.Body.String() != "raw file bytes" {
		t.Fatalf("unexpected body: %q", rec.Body.String())
	}

	preflight := httptest.NewRecorder()
	h.ServeHTTP(preflight, httptest.NewRequest(http.MethodOptions, "/submissions", nil))
	if preflight.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", preflight.Code)
	}
	if origin := preflight.Header().Get("Access-Control-Allow-Origin"); origin != "*" {
		t.Fatalf("unexpected CORS origin: %q", origin)
	}
}

func TestGetProxyUnavailable(t *testing.T) {
	storing := newStoringServer(t)
	defer storing.Close()

	analysis := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	analysisURL := analysis.URL
	analysis.Close()

	h := newGateway(storing.URL, analysisURL)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/reports/report-1", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}

	var payload errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if payload.Service != "file-analysis-service" {
		t.Fatalf("unexpected service: %+v", payload)
	}
}

func TestHealth(t *testing.T) {
	storing := newStoringServer(t)
	defer storing.Close()
	analysis := newAnalysisServer(t)
	defer analysis.Close()

	h := newGateway(storing.URL, analysis.URL)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var payload healthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if payload.Status != "ok" || payload.Services["file-storing-service"] != "ok" {
		t.Fatalf("unexpected health: %+v", payload)
	}
}
