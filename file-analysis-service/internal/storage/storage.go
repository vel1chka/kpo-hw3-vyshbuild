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

var ErrNotFound = errors.New("report not found")

type Check struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Details string `json:"details"`
}

// Report — сохранённый результат проверки сдачи.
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

type reportsFile struct {
	Reports []Report `json:"reports"`
}

// Store держит отчёты в памяти и сохраняет их в reports.json.
type Store struct {
	mu      sync.RWMutex
	path    string
	reports map[string]*Report
}

func New(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	s := &Store{
		path:    filepath.Join(dataDir, "reports.json"),
		reports: make(map[string]*Report),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read reports: %w", err)
	}

	var file reportsFile
	if err := json.Unmarshal(data, &file); err != nil {
		return fmt.Errorf("parse reports: %w", err)
	}
	for i := range file.Reports {
		report := file.Reports[i]
		s.reports[report.ReportID] = &report
	}
	return nil
}

// Save добавляет отчёт и атомарно обновляет reports.json.
func (s *Store) Save(report Report) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.reports[report.ReportID]; ok {
		return fmt.Errorf("report %s already exists", report.ReportID)
	}
	if report.Checks == nil {
		report.Checks = make([]Check, 0)
	}
	if report.Logs == nil {
		report.Logs = make([]string, 0)
	}

	stored := report
	s.reports[report.ReportID] = &stored
	if err := s.persistLocked(); err != nil {
		delete(s.reports, report.ReportID)
		return fmt.Errorf("persist reports: %w", err)
	}
	return nil
}

func (s *Store) Get(reportID string) (*Report, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	report, ok := s.reports[reportID]
	if !ok {
		return nil, ErrNotFound
	}
	copy := *report
	return &copy, nil
}

// ByAssignment возвращает все отчёты по заданию, новые сверху.
func (s *Store) ByAssignment(assignmentID string) []Report {
	s.mu.RLock()
	defer s.mu.RUnlock()

	reports := make([]Report, 0)
	for _, report := range s.reports {
		if report.AssignmentID == assignmentID {
			reports = append(reports, *report)
		}
	}
	sort.Slice(reports, func(i, j int) bool {
		if reports[i].CreatedAt == reports[j].CreatedAt {
			return reports[i].ReportID < reports[j].ReportID
		}
		return reports[i].CreatedAt > reports[j].CreatedAt
	})
	return reports
}

func (s *Store) persistLocked() error {
	list := make([]Report, 0, len(s.reports))
	for _, report := range s.reports {
		list = append(list, *report)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].ReportID < list[j].ReportID
	})

	data, err := json.MarshalIndent(reportsFile{Reports: list}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path, data)
}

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
