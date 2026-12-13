package analyzer

import (
	"archive/zip"
	"bytes"
	"testing"
)

func makeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()

	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for name, content := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func TestAnalyze(t *testing.T) {
	goProject := makeZip(t, map[string]string{
		"go.mod":    "module demo\n\ngo 1.22\n",
		"main.go":   "package main\n\nfunc main() {}\n",
		"README.md": "# demo\n",
	})
	readmeOnly := makeZip(t, map[string]string{
		"README.md": "# только описание\n",
	})
	serviceOnly := makeZip(t, map[string]string{
		"__MACOSX/._main.go": "junk",
		".DS_Store":          "junk",
	})

	tests := []struct {
		name     string
		fileName string
		data     []byte
		want     string
	}{
		{"валидный go-проект", "project.zip", goProject, "SUCCESS"},
		{"пустой файл", "empty.zip", nil, "FAILED"},
		{"битый zip", "broken.zip", []byte("this is definitely not a zip"), "FAILED"},
		{"zip из одного README", "homework.zip", readmeOnly, "FAILED"},
		{"zip только из мусора", "mac.zip", serviceOnly, "FAILED"},
		{"одиночный go-файл", "main.go", []byte("package main\n\nfunc main() {}\n"), "SUCCESS"},
		{"одиночный python-файл", "solution.py", []byte("print('hello')\n"), "SUCCESS"},
		{"неподдерживаемый формат", "notes.txt", []byte("hello"), "FAILED"},
		{"невалидный utf-8", "broken.go", []byte{0xff, 0xfe, 0xfd}, "FAILED"},
		{"пустой по смыслу исходник", "spaces.go", []byte(" \n\t\n"), "FAILED"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := Analyze(tc.fileName, tc.data)
			if result.Status != tc.want {
				t.Fatalf("status = %s, want %s; logs: %v", result.Status, tc.want, result.Logs)
			}
			if result.Passed != (tc.want == "SUCCESS") {
				t.Fatalf("passed = %v, status = %s", result.Passed, result.Status)
			}
			if result.Summary == "" {
				t.Fatal("summary must not be empty")
			}
			if len(result.Checks) == 0 {
				t.Fatal("checks must not be empty")
			}
			if len(result.Logs) == 0 {
				t.Fatal("logs must not be empty")
			}
			for _, line := range result.Logs {
				if len(line) < 6 || line[0] != '[' {
					t.Fatalf("log line without prefix: %q", line)
				}
			}
		})
	}
}

func TestAnalyzeZeroBytesFailsFast(t *testing.T) {
	result := Analyze("main.go", []byte{})
	if result.Status != "FAILED" {
		t.Fatalf("expected FAILED, got %s", result.Status)
	}
	if len(result.Checks) != 1 || result.Checks[0].Passed {
		t.Fatalf("expected single failed size check, got %+v", result.Checks)
	}
}
