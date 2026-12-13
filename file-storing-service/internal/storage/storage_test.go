package storage

import (
	"bytes"
	"testing"
)

func TestSaveAndLoad(t *testing.T) {
	dir := t.TempDir()

	store, err := New(dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	empty := Submission{
		SubmissionID: "sub-empty",
		ArtifactID:   "art-empty",
		StudentName:  "Иван",
		AssignmentID: "ДЗ-1",
		FileName:     "empty.go",
		SizeBytes:    0,
		UploadedAt:   "2026-01-01T00:00:00Z",
	}
	if err := store.Save(empty, nil); err != nil {
		t.Fatalf("Save empty: %v", err)
	}

	data := []byte("package main\n")
	full := Submission{
		SubmissionID: "sub-full",
		ArtifactID:   "art-full",
		StudentName:  "Пётр",
		AssignmentID: "ДЗ-2",
		FileName:     "main.go",
		SizeBytes:    int64(len(data)),
		UploadedAt:   "2026-01-02T00:00:00Z",
	}
	if err := store.Save(full, data); err != nil {
		t.Fatalf("Save full: %v", err)
	}

	got, err := store.Get("art-full")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.FileName != "main.go" || got.StudentName != "Пётр" {
		t.Fatalf("unexpected metadata: %+v", got)
	}

	content, err := store.Content("art-full")
	if err != nil {
		t.Fatalf("Content: %v", err)
	}
	if !bytes.Equal(content, data) {
		t.Fatalf("content mismatch: %q", content)
	}

	emptyContent, err := store.Content("art-empty")
	if err != nil {
		t.Fatalf("Content empty: %v", err)
	}
	if len(emptyContent) != 0 {
		t.Fatalf("expected empty content, got %d bytes", len(emptyContent))
	}

	// Данные должны переживать перезапуск сервиса.
	reloaded, err := New(dir)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if _, err := reloaded.Get("art-full"); err != nil {
		t.Fatalf("Get after reload: %v", err)
	}
	if _, err := reloaded.Get("art-empty"); err != nil {
		t.Fatalf("Get empty after reload: %v", err)
	}
}

func TestNotFound(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if _, err := store.Get("missing"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if _, err := store.Content("missing"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
