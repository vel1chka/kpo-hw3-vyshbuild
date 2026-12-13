package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"vyshbuild/file-analysis-service/internal/analyzer"
	"vyshbuild/file-analysis-service/internal/client"
	"vyshbuild/file-analysis-service/internal/storage"
)

var (
	ErrReportNotFound     = errors.New("report not found")
	ErrArtifactNotFound   = errors.New("artifact not found")
	ErrStoringUnavailable = errors.New("file-storing-service unavailable")
)

// AnalyzeInput — метаданные сдачи, которые приходят от API Gateway.
type AnalyzeInput struct {
	SubmissionID string `json:"submission_id"`
	ArtifactID   string `json:"artifact_id"`
	StudentName  string `json:"student_name"`
	AssignmentID string `json:"assignment_id"`
	FileName     string `json:"file_name"`
	SizeBytes    int64  `json:"size_bytes"`
}

type Service struct {
	store  *storage.Store
	client *client.StoringClient
}

func New(store *storage.Store, storing *client.StoringClient) *Service {
	return &Service{store: store, client: storing}
}

// Analyze скачивает файл, прогоняет эвристику и сохраняет отчёт.
func (s *Service) Analyze(ctx context.Context, input AnalyzeInput) (*storage.Report, error) {
	data, err := s.client.Download(ctx, input.ArtifactID)
	if err != nil {
		if errors.Is(err, client.ErrNotFound) {
			return nil, ErrArtifactNotFound
		}
		return nil, ErrStoringUnavailable
	}

	result := analyzer.Analyze(input.FileName, data)

	checks := make([]storage.Check, 0, len(result.Checks))
	for _, check := range result.Checks {
		checks = append(checks, storage.Check{
			Name:    check.Name,
			Passed:  check.Passed,
			Details: check.Details,
		})
	}

	reportID, err := newID()
	if err != nil {
		return nil, fmt.Errorf("generate report id: %w", err)
	}

	report := storage.Report{
		ReportID:     reportID,
		SubmissionID: input.SubmissionID,
		ArtifactID:   input.ArtifactID,
		StudentName:  input.StudentName,
		AssignmentID: input.AssignmentID,
		FileName:     input.FileName,
		SizeBytes:    int64(len(data)),
		Status:       result.Status,
		Passed:       result.Passed,
		Summary:      result.Summary,
		Checks:       checks,
		Logs:         result.Logs,
		CreatedAt:    time.Now().UTC().Format(time.RFC3339),
	}

	if err := s.store.Save(report); err != nil {
		return nil, fmt.Errorf("save report: %w", err)
	}
	return &report, nil
}

func (s *Service) Get(reportID string) (*storage.Report, error) {
	report, err := s.store.Get(reportID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, ErrReportNotFound
	}
	return report, err
}

func (s *Service) ByAssignment(assignmentID string) []storage.Report {
	return s.store.ByAssignment(assignmentID)
}

func newID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
