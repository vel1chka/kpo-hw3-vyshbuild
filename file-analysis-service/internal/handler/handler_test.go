package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"vyshbuild/file-analysis-service/internal/client"
	"vyshbuild/file-analysis-service/internal/service"
	"vyshbuild/file-analysis-service/internal/storage"
)

func newTestHandler(t *testing.T, storingURL string) (http.Handler, *storage.Store) {
	t.Helper()

	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	svc := service.New(store, client.NewStoring(storingURL))
	return New(svc), store
}

func analyzeRequest(t *testing.T, artifactID string) *http.Request {
	t.Helper()

	payload := map[string]any{
		"submission_id": "sub-1",
		"artifact_id":   artifactID,
		"student_name":  "Иван",
		"assignment_id": "ДЗ-1",
		"file_name":     "main.go",
		"size_bytes":    23,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/analyze", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestEmptyAssignmentReturnsEmptyArray(t *testing.T) {
	h, _ := newTestHandler(t, "http://127.0.0.1:1")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assignments/ДЗ-404/reports", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"reports":null`) {
		t.Fatalf("reports must be an empty array, got %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"reports":[]`) {
		t.Fatalf("expected empty reports array, got %s", rec.Body.String())
	}

	var summary assignmentSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &summary); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	if summary.Reports == nil || len(summary.Reports) != 0 || summary.Total != 0 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

func TestAnalyzeEmptyFileAndRenderHTML(t *testing.T) {
	storing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
	}))
	defer storing.Close()

	h, _ := newTestHandler(t, storing.URL)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, analyzeRequest(t, "art-empty"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	var report storage.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if report.Status != "FAILED" || report.Passed {
		t.Fatalf("empty file must fail, got %+v", report)
	}
	if report.ReportID == "" {
		t.Fatal("report_id must be set")
	}

	viewRec := httptest.NewRecorder()
	h.ServeHTTP(viewRec, httptest.NewRequest(http.MethodGet, "/reports/"+report.ReportID+"/view", nil))
	if viewRec.Code != http.StatusOK {
		t.Fatalf("expected 200 view, got %d: %s", viewRec.Code, viewRec.Body.String())
	}
	if ct := viewRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("unexpected content type: %q", ct)
	}
	if !strings.Contains(viewRec.Body.String(), "Иван") || !strings.Contains(viewRec.Body.String(), "FAILED") {
		t.Fatalf("html must contain student and status, got %s", viewRec.Body.String())
	}
}

func TestAnalyzeStoringUnavailable(t *testing.T) {
	storing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	storingURL := storing.URL
	storing.Close()

	h, _ := newTestHandler(t, storingURL)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, analyzeRequest(t, "art-1"))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}

	var payload errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if payload.Error != "service_unavailable" || payload.Service != "file-storing-service" {
		t.Fatalf("unexpected error payload: %+v", payload)
	}
}

func TestAnalyzeArtifactNotFound(t *testing.T) {
	storing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"not_found"}`, http.StatusNotFound)
	}))
	defer storing.Close()

	h, _ := newTestHandler(t, storing.URL)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, analyzeRequest(t, "missing"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestReportNotFound(t *testing.T) {
	h, _ := newTestHandler(t, "http://127.0.0.1:1")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/reports/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}
