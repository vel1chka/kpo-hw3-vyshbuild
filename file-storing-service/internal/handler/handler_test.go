package handler

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"vyshbuild/file-storing-service/internal/service"
	"vyshbuild/file-storing-service/internal/storage"
)

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	return New(service.New(store))
}

func multipartRequest(t *testing.T, student, assignment, fileName string, data []byte, withFile bool) *http.Request {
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
			t.Fatalf("write file part: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/files", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func decodeSubmission(t *testing.T, rec *httptest.ResponseRecorder) storage.Submission {
	t.Helper()
	var sub storage.Submission
	if err := json.Unmarshal(rec.Body.Bytes(), &sub); err != nil {
		t.Fatalf("decode submission: %v, body: %s", err, rec.Body.String())
	}
	return sub
}

func TestCreateEmptyFileAndReadIt(t *testing.T) {
	h := newTestHandler(t)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, multipartRequest(t, "Иван", "ДЗ-1", "empty.go", nil, true))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	sub := decodeSubmission(t, rec)
	if sub.ArtifactID == "" || sub.SubmissionID == "" {
		t.Fatalf("ids must be set: %+v", sub)
	}
	if sub.SizeBytes != 0 {
		t.Fatalf("expected zero size, got %d", sub.SizeBytes)
	}

	metaRec := httptest.NewRecorder()
	h.ServeHTTP(metaRec, httptest.NewRequest(http.MethodGet, "/files/"+sub.ArtifactID, nil))
	if metaRec.Code != http.StatusOK {
		t.Fatalf("expected 200 metadata, got %d", metaRec.Code)
	}

	contentRec := httptest.NewRecorder()
	h.ServeHTTP(contentRec, httptest.NewRequest(http.MethodGet, "/files/"+sub.ArtifactID+"/content", nil))
	if contentRec.Code != http.StatusOK {
		t.Fatalf("expected 200 content, got %d", contentRec.Code)
	}
	if contentRec.Body.Len() != 0 {
		t.Fatalf("expected empty body, got %d bytes", contentRec.Body.Len())
	}
	if got := contentRec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("unexpected content type: %q", got)
	}
}

func TestCreateAndDownloadContent(t *testing.T) {
	h := newTestHandler(t)
	data := []byte("package main\n\nfunc main() {}\n")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, multipartRequest(t, "Мария", "ДЗ-2", "../../main.go", data, true))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	sub := decodeSubmission(t, rec)
	if sub.FileName != "main.go" {
		t.Fatalf("file name must be sanitized, got %q", sub.FileName)
	}
	if sub.SizeBytes != int64(len(data)) {
		t.Fatalf("unexpected size: %d", sub.SizeBytes)
	}

	contentRec := httptest.NewRecorder()
	h.ServeHTTP(contentRec, httptest.NewRequest(http.MethodGet, "/files/"+sub.ArtifactID+"/content", nil))
	if contentRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", contentRec.Code)
	}
	if !bytes.Equal(contentRec.Body.Bytes(), data) {
		t.Fatalf("content mismatch: %q", contentRec.Body.String())
	}
}

func TestValidationAndNotFound(t *testing.T) {
	h := newTestHandler(t)

	cases := []struct {
		name string
		req  *http.Request
	}{
		{"empty student", multipartRequest(t, "", "ДЗ-1", "main.go", []byte("x"), true)},
		{"empty assignment", multipartRequest(t, "Иван", "", "main.go", []byte("x"), true)},
		{"no file", multipartRequest(t, "Иван", "ДЗ-1", "", nil, false)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, tc.req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/files/unknown", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 metadata, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/files/unknown/content", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 content, got %d", rec.Code)
	}
}
