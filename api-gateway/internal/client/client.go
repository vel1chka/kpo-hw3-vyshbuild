package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// ErrUnavailable означает, что сервис не ответил по сети.
var ErrUnavailable = errors.New("service unavailable")

// HTTPError — сервис ответил, но кодом, отличным от ожидаемого.
type HTTPError struct {
	StatusCode int
	Body       string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("service responded with status %d", e.StatusCode)
}

type Submission struct {
	SubmissionID string `json:"submission_id"`
	ArtifactID   string `json:"artifact_id"`
	StudentName  string `json:"student_name"`
	AssignmentID string `json:"assignment_id"`
	FileName     string `json:"file_name"`
	SizeBytes    int64  `json:"size_bytes"`
	UploadedAt   string `json:"uploaded_at"`
}

type Check struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Details string `json:"details"`
}

type Report struct {
	ReportID     string   `json:"report_id"`
	SubmissionID string   `json:"submission_id"`
	ArtifactID   string   `json:"artifact_id"`
	StudentName  string   `json:"student_name"`
	AssignmentID string   `json:"assignment_id"`
	FileName     string   `json:"file_name"`
	SizeBytes    int64    `json:"size_bytes"`
	Status       string   `json:"status"`
	Passed       bool     `json:"passed"`
	Summary      string   `json:"summary"`
	Checks       []Check  `json:"checks"`
	Logs         []string `json:"logs"`
	CreatedAt    string   `json:"created_at"`
}

// Client — HTTP-клиент к одному внутреннему сервису.
type Client struct {
	baseURL string
	http    *http.Client
}

func New(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 5 * time.Second},
	}
}

// Upload отправляет файл в file-storing-service.
func (c *Client) Upload(ctx context.Context, studentName, assignmentID, fileName string, data []byte) (*Submission, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	if err := writer.WriteField("student_name", studentName); err != nil {
		return nil, fmt.Errorf("build multipart: %w", err)
	}
	if err := writer.WriteField("assignment_id", assignmentID); err != nil {
		return nil, fmt.Errorf("build multipart: %w", err)
	}
	part, err := writer.CreateFormFile("file", fileName)
	if err != nil {
		return nil, fmt.Errorf("build multipart: %w", err)
	}
	if _, err := part.Write(data); err != nil {
		return nil, fmt.Errorf("build multipart: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("build multipart: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/files", &body)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}

	var sub Submission
	if err := decodeResponse(resp, http.StatusCreated, &sub); err != nil {
		return nil, err
	}
	return &sub, nil
}

// Analyze просит file-analysis-service проверить сохранённый артефакт
func (c *Client) Analyze(ctx context.Context, sub *Submission) (*Report, error) {
	payload := struct {
		SubmissionID string `json:"submission_id"`
		ArtifactID   string `json:"artifact_id"`
		StudentName  string `json:"student_name"`
		AssignmentID string `json:"assignment_id"`
		FileName     string `json:"file_name"`
		SizeBytes    int64  `json:"size_bytes"`
	}{
		SubmissionID: sub.SubmissionID,
		ArtifactID:   sub.ArtifactID,
		StudentName:  sub.StudentName,
		AssignmentID: sub.AssignmentID,
		FileName:     sub.FileName,
		SizeBytes:    sub.SizeBytes,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/analyze", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}

	var report Report
	if err := decodeResponse(resp, http.StatusCreated, &report); err != nil {
		return nil, err
	}
	return &report, nil
}

// Get выполняет GET-запрос к внутреннему сервису и возвращает ответ как есть
func (c *Client) Get(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return resp, nil
}

func decodeResponse(resp *http.Response, expectedStatus int, out any) error {
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if resp.StatusCode != expectedStatus {
		return &HTTPError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(body))}
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}
