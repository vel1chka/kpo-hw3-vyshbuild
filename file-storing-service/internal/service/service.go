package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"vyshbuild/file-storing-service/internal/storage"
)

// ErrInvalidInput возвращается при пустых обязательных полях.
var ErrInvalidInput = errors.New("invalid input")

// Service создаёт сдачи и читает сохранённые артефакты.
type Service struct {
	store *storage.Store
}

func New(store *storage.Store) *Service {
	return &Service{store: store}
}

// Create сохраняет файл и возвращает запись о сдаче.
func (s *Service) Create(studentName, assignmentID, fileName string, data []byte) (*storage.Submission, error) {
	studentName = strings.TrimSpace(studentName)
	assignmentID = strings.TrimSpace(assignmentID)
	if studentName == "" || assignmentID == "" {
		return nil, ErrInvalidInput
	}

	submissionID, err := newID()
	if err != nil {
		return nil, fmt.Errorf("generate submission id: %w", err)
	}
	artifactID, err := newID()
	if err != nil {
		return nil, fmt.Errorf("generate artifact id: %w", err)
	}

	sub := storage.Submission{
		SubmissionID: submissionID,
		ArtifactID:   artifactID,
		StudentName:  studentName,
		AssignmentID: assignmentID,
		FileName:     fileName,
		SizeBytes:    int64(len(data)),
		UploadedAt:   time.Now().UTC().Format(time.RFC3339),
	}
	if err := s.store.Save(sub, data); err != nil {
		return nil, err
	}
	return &sub, nil
}

func (s *Service) Get(artifactID string) (*storage.Submission, error) {
	return s.store.Get(artifactID)
}

func (s *Service) Content(artifactID string) ([]byte, error) {
	return s.store.Content(artifactID)
}

func newID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
