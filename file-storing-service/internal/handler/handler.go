package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"vyshbuild/file-storing-service/internal/service"
	"vyshbuild/file-storing-service/internal/storage"
)

const maxUploadBytes = 20 << 20 // 20 МБ

type Handler struct {
	svc *service.Service
}

func New(svc *service.Service) http.Handler {
	h := &Handler{svc: svc}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /files", h.create)
	mux.HandleFunc("GET /files/{artifact_id}", h.get)
	mux.HandleFunc("GET /files/{artifact_id}/content", h.content)
	mux.HandleFunc("GET /health", h.health)
	return mux
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)

	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", "размер файла не должен превышать 20 МБ")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_multipart", "не удалось разобрать multipart/form-data")
		return
	}

	studentName := strings.TrimSpace(r.FormValue("student_name"))
	assignmentID := strings.TrimSpace(r.FormValue("assignment_id"))
	if studentName == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "поле student_name обязательно")
		return
	}
	if assignmentID == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "поле assignment_id обязательно")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", "поле file обязательно")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read_error", "не удалось прочитать загруженный файл")
		return
	}
	if len(data) > maxUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", "размер файла не должен превышать 20 МБ")
		return
	}

	sub, err := h.svc.Create(studentName, assignmentID, sanitizeFileName(header.Filename), data)
	if err != nil {
		log.Printf("create submission: %v", err)
		writeError(w, http.StatusInternalServerError, "storage_error", "не удалось сохранить файл")
		return
	}

	writeJSON(w, http.StatusCreated, sub)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	sub, err := h.svc.Get(r.PathValue("artifact_id"))
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "артефакт не найден")
		return
	}
	if err != nil {
		log.Printf("get submission: %v", err)
		writeError(w, http.StatusInternalServerError, "storage_error", "не удалось прочитать метаданные")
		return
	}
	writeJSON(w, http.StatusOK, sub)
}

func (h *Handler) content(w http.ResponseWriter, r *http.Request) {
	artifactID := r.PathValue("artifact_id")

	sub, err := h.svc.Get(artifactID)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "артефакт не найден")
		return
	}
	if err != nil {
		log.Printf("get submission: %v", err)
		writeError(w, http.StatusInternalServerError, "storage_error", "не удалось прочитать метаданные")
		return
	}

	data, err := h.svc.Content(artifactID)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "артефакт не найден")
		return
	}
	if err != nil {
		log.Printf("read content: %v", err)
		writeError(w, http.StatusInternalServerError, "storage_error", "не удалось прочитать файл")
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": sub.FileName})
	if disposition != "" {
		w.Header().Set("Content-Disposition", disposition)
	}
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(data); err != nil {
		log.Printf("write content: %v", err)
	}
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "file-storing-service",
	})
}

func sanitizeFileName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(name)
	if name == "" || name == "." || name == "/" {
		return "file"
	}
	return name
}

type errorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorResponse{Error: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("encode response: %v", err)
	}
}
