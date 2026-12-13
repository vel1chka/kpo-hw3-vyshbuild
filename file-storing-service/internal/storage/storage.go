package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// ErrNotFound возвращается, когда сдача с таким artifact_id не найдена.
var ErrNotFound = errors.New("submission not found")

// Submission — запись о сдаче вместе со ссылкой на сохранённый файл.
type Submission struct {
	SubmissionID string `json:"submission_id"`
	ArtifactID   string `json:"artifact_id"`
	StudentName  string `json:"student_name"`
	AssignmentID string `json:"assignment_id"`
	FileName     string `json:"file_name"`
	SizeBytes    int64  `json:"size_bytes"`
	UploadedAt   string `json:"uploaded_at"`
}

type metadataFile struct {
	Submissions []Submission `json:"submissions"`
}

// Store хранит файлы на диске, а метаданные в metadata.json.
type Store struct {
	mu          sync.RWMutex
	blobDir     string
	metaPath    string
	submissions map[string]*Submission
}

// New создаёт каталоги данных и загружает уже сохранённые метаданные.
func New(dataDir string) (*Store, error) {
	blobDir := filepath.Join(dataDir, "blobs")
	if err := os.MkdirAll(blobDir, 0o755); err != nil {
		return nil, fmt.Errorf("create blob dir: %w", err)
	}

	s := &Store{
		blobDir:     blobDir,
		metaPath:    filepath.Join(dataDir, "metadata.json"),
		submissions: make(map[string]*Submission),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.metaPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read metadata: %w", err)
	}

	var meta metadataFile
	if err := json.Unmarshal(data, &meta); err != nil {
		return fmt.Errorf("parse metadata: %w", err)
	}
	for i := range meta.Submissions {
		sub := meta.Submissions[i]
		s.submissions[sub.ArtifactID] = &sub
	}
	return nil
}

// Save записывает файл на диск и добавляет запись в metadata.json.
func (s *Store) Save(sub Submission, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.submissions[sub.ArtifactID]; ok {
		return fmt.Errorf("artifact %s already exists", sub.ArtifactID)
	}

	blobPath := filepath.Join(s.blobDir, sub.ArtifactID)
	if err := writeFileAtomic(blobPath, data); err != nil {
		return fmt.Errorf("write blob: %w", err)
	}

	stored := sub
	s.submissions[sub.ArtifactID] = &stored
	if err := s.persistLocked(); err != nil {
		delete(s.submissions, sub.ArtifactID)
		_ = os.Remove(blobPath)
		return fmt.Errorf("persist metadata: %w", err)
	}
	return nil
}

// Get возвращает метаданные сдачи.
func (s *Store) Get(artifactID string) (*Submission, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sub, ok := s.submissions[artifactID]
	if !ok {
		return nil, ErrNotFound
	}
	copy := *sub
	return &copy, nil
}

// Content возвращает сохранённые байты файла.
func (s *Store) Content(artifactID string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, ok := s.submissions[artifactID]; !ok {
		return nil, ErrNotFound
	}
	data, err := os.ReadFile(filepath.Join(s.blobDir, artifactID))
	if err != nil {
		return nil, fmt.Errorf("read blob: %w", err)
	}
	return data, nil
}

func (s *Store) persistLocked() error {
	list := make([]Submission, 0, len(s.submissions))
	for _, sub := range s.submissions {
		list = append(list, *sub)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].ArtifactID < list[j].ArtifactID
	})

	data, err := json.MarshalIndent(metadataFile{Submissions: list}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.metaPath, data)
}

// writeFileAtomic пишет файл через временный файл в том же каталоге и rename,
// чтобы при сбое не оставить наполовину записанный metadata.json.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()

	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()

	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
