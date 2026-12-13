package analyzer

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Check — одна проверка внутри отчёта о сборке.
type Check struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Details string `json:"details"`
}

// Result — итог эвристической проверки.
type Result struct {
	Status  string   `json:"status"`
	Passed  bool     `json:"passed"`
	Summary string   `json:"summary"`
	Checks  []Check  `json:"checks"`
	Logs    []string `json:"logs"`
}

var sourceExtensions = map[string]bool{
	".go":    true,
	".py":    true,
	".cpp":   true,
	".c":     true,
	".h":     true,
	".hpp":   true,
	".java":  true,
	".js":    true,
	".ts":    true,
	".rs":    true,
	".cs":    true,
	".swift": true,
}

var buildFiles = map[string]bool{
	"go.mod":           true,
	"makefile":         true,
	"cmakelists.txt":   true,
	"dockerfile":       true,
	"package.json":     true,
	"requirements.txt": true,
	"pyproject.toml":   true,
	"pom.xml":          true,
	"cargo.toml":       true,
}

var entryPointMarkers = []string{
	"func main",
	"int main",
	`if __name__ == "__main__"`,
	"public static void main",
}

// Analyze проверяет, похож ли файл на собираемый проект.
// Настоящая компиляция не запускается: это набор безопасных эвристик.
func Analyze(fileName string, data []byte) Result {
	checks := make([]Check, 0, 5)
	logs := make([]string, 0, 10)
	ext := strings.ToLower(filepath.Ext(fileName))

	logs = append(logs, fmt.Sprintf("[INFO] Файл %q, размер %d байт", fileName, len(data)))
	if ext == "" {
		logs = append(logs, "[INFO] Расширение не указано")
	} else {
		logs = append(logs, fmt.Sprintf("[INFO] Расширение: %s", ext))
	}

	sizePassed := len(data) > 0
	checks = append(checks, Check{
		Name:    "Размер файла",
		Passed:  sizePassed,
		Details: sizeDetails(len(data)),
	})
	if !sizePassed {
		logs = append(logs, "[FAIL] Файл пустой, проверять нечего")
		return buildResult(checks, logs, "Файл пустой (0 байт)")
	}
	logs = append(logs, "[OK] Размер файла больше нуля")

	switch {
	case ext == ".zip":
		return analyzeZip(data, checks, logs)
	case sourceExtensions[ext]:
		return analyzeSource(data, checks, logs)
	default:
		checks = append(checks, Check{
			Name:    "Поддерживаемый формат",
			Passed:  false,
			Details: fmt.Sprintf("Формат %q не поддерживается", displayExt(ext)),
		})
		logs = append(logs, fmt.Sprintf("[FAIL] Формат %q не поддерживается, нужен исходник или zip", displayExt(ext)))
		return buildResult(checks, logs, "Формат файла не поддерживается")
	}
}

func analyzeZip(data []byte, checks []Check, logs []string) Result {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		checks = append(checks, Check{
			Name:    "Целостность архива",
			Passed:  false,
			Details: "Архив не открывается: " + err.Error(),
		})
		logs = append(logs, "[FAIL] Не удалось открыть zip: "+err.Error())
		return buildResult(checks, logs, "Архив повреждён или это не zip")
	}

	checks = append(checks, Check{
		Name:    "Целостность архива",
		Passed:  true,
		Details: "Архив открывается",
	})
	logs = append(logs, "[OK] Архив открывается")

	usefulPaths := make([]string, 0, len(zr.File))
	sourceFiles := 0
	buildMarkers := 0
	entryPoints := 0
	markersInCode := 0

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}

		name := f.Name
		if strings.HasPrefix(name, "__MACOSX/") || strings.Contains(name, "/__MACOSX/") {
			continue
		}
		base := path.Base(name)
		if base == ".DS_Store" {
			continue
		}

		usefulPaths = append(usefulPaths, name)
		lowerBase := strings.ToLower(base)
		ext := strings.ToLower(path.Ext(lowerBase))

		if sourceExtensions[ext] {
			sourceFiles++
			if zipFileHasEntryPoint(f) {
				markersInCode++
			}
		}
		if buildFiles[lowerBase] {
			buildMarkers++
		}
		if isEntryPointName(lowerBase) {
			entryPoints++
		}
	}

	if len(usefulPaths) == 0 {
		checks = append(checks, Check{
			Name:    "Полезные файлы",
			Passed:  false,
			Details: "В архиве только служебные файлы",
		})
		logs = append(logs, "[FAIL] После удаления служебных файлов архив пуст")
		return buildResult(checks, logs, "В архиве нет полезных файлов")
	}

	checks = append(checks, Check{
		Name:    "Полезные файлы",
		Passed:  true,
		Details: fmt.Sprintf("Файлов в архиве: %d", len(usefulPaths)),
	})
	logs = append(logs, fmt.Sprintf("[OK] Полезных файлов: %d", len(usefulPaths)))

	if sourceFiles == 0 {
		checks = append(checks, Check{
			Name:    "Исходный код",
			Passed:  false,
			Details: "Нет файлов исходного кода (.go, .py, .java и т.п.)",
		})
		logs = append(logs, "[FAIL] В архиве нет исходного кода, только документы или данные")
		return buildResult(checks, logs, "В архиве нет исходного кода")
	}

	checks = append(checks, Check{
		Name:    "Исходный код",
		Passed:  true,
		Details: fmt.Sprintf("Файлов исходного кода: %d", sourceFiles),
	})
	logs = append(logs, fmt.Sprintf("[OK] Файлов исходного кода: %d", sourceFiles))

	buildDetails := fmt.Sprintf(
		"Файлы сборки: %d, точки входа: %d, main в коде: %d",
		buildMarkers, entryPoints, markersInCode,
	)
	if buildMarkers == 0 && entryPoints == 0 && markersInCode == 0 {
		checks = append(checks, Check{
			Name:    "Признаки сборки",
			Passed:  false,
			Details: buildDetails + " (ничего не найдено)",
		})
		logs = append(logs, "[FAIL] Нет файла сборки, точки входа или функции main")
		return buildResult(checks, logs, "Не нашёл признаков собираемого проекта")
	}

	checks = append(checks, Check{
		Name:    "Признаки сборки",
		Passed:  true,
		Details: buildDetails,
	})
	logs = append(logs, "[OK] Признаки собираемого проекта найдены")

	return buildResult(checks, logs, "Архив похож на собираемый проект")
}

func analyzeSource(data []byte, checks []Check, logs []string) Result {
	validUTF8 := utf8.Valid(data)
	checks = append(checks, Check{
		Name:    "Кодировка UTF-8",
		Passed:  validUTF8,
		Details: "Файл является валидным UTF-8",
	})
	if !validUTF8 {
		checks[len(checks)-1].Details = "Файл содержит невалидные UTF-8 последовательности"
		logs = append(logs, "[FAIL] Файл не является валидным UTF-8")
		return buildResult(checks, logs, "Исходник не в UTF-8")
	}
	logs = append(logs, "[OK] Файл является валидным UTF-8")

	nonEmpty := strings.TrimSpace(string(data)) != ""
	checks = append(checks, Check{
		Name:    "Содержимое",
		Passed:  nonEmpty,
		Details: "Код не пустой",
	})
	if !nonEmpty {
		checks[len(checks)-1].Details = "После удаления пробелов файл пустой"
		logs = append(logs, "[FAIL] В исходнике нет кода, только пробелы и переводы строк")
		return buildResult(checks, logs, "Исходник пустой")
	}
	logs = append(logs, "[OK] В файле есть код")

	return buildResult(checks, logs, "Исходный файл выглядит корректно")
}

func buildResult(checks []Check, logs []string, summary string) Result {
	passed := len(checks) > 0
	for _, check := range checks {
		if !check.Passed {
			passed = false
			break
		}
	}

	status := "SUCCESS"
	if !passed {
		status = "FAILED"
	}

	logs = append(logs, fmt.Sprintf("[INFO] Итог: %s", status))
	return Result{
		Status:  status,
		Passed:  passed,
		Summary: summary,
		Checks:  checks,
		Logs:    logs,
	}
}

func zipFileHasEntryPoint(f *zip.File) bool {
	rc, err := f.Open()
	if err != nil {
		return false
	}
	defer rc.Close()

	buf, err := io.ReadAll(io.LimitReader(rc, 1<<20))
	if err != nil {
		return false
	}
	content := string(buf)
	for _, marker := range entryPointMarkers {
		if strings.Contains(content, marker) {
			return true
		}
	}
	return false
}

func isEntryPointName(lowerBase string) bool {
	for _, prefix := range []string{"main.", "app.", "index."} {
		if strings.HasPrefix(lowerBase, prefix) {
			return true
		}
	}
	return false
}

func sizeDetails(size int) string {
	if size == 0 {
		return "Файл пустой"
	}
	return fmt.Sprintf("%d байт", size)
}

func displayExt(ext string) string {
	if ext == "" {
		return "без расширения"
	}
	return ext
}
