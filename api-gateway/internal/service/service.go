package service

import (
	"context"

	"vyshbuild/api-gateway/internal/client"
)

// OrchestrationError говорит, на каком шаге сдачи упал вызов.
type OrchestrationError struct {
	Service    string
	Submission *client.Submission
	Err        error
}

func (e *OrchestrationError) Error() string {
	return e.Service + ": " + e.Err.Error()
}

func (e *OrchestrationError) Unwrap() error {
	return e.Err
}

type Result struct {
	Submission *client.Submission
	Report     *client.Report
}

// Service оркестрирует сценарий «сохранить файл, затем проверить его»
type Service struct {
	storing  *client.Client
	analysis *client.Client
}

func New(storing, analysis *client.Client) *Service {
	return &Service{storing: storing, analysis: analysis}
}

func (s *Service) Submit(ctx context.Context, studentName, assignmentID, fileName string, data []byte) (*Result, error) {
	sub, err := s.storing.Upload(ctx, studentName, assignmentID, fileName, data)
	if err != nil {
		return nil, &OrchestrationError{
			Service: "file-storing-service",
			Err:     err,
		}
	}

	report, err := s.analysis.Analyze(ctx, sub)
	if err != nil {
		return nil, &OrchestrationError{
			Service:    "file-analysis-service",
			Submission: sub,
			Err:        err,
		}
	}

	return &Result{Submission: sub, Report: report}, nil
}
