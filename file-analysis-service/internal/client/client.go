package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxFileBytes = 20 << 20

var (
	// ErrNotFound — файла с таким artifact_id нет в file-storing-service.
	ErrNotFound = errors.New("artifact not found")
	// ErrUnavailable — сервис хранения недоступен или ответил ошибкой.
	ErrUnavailable = errors.New("file-storing-service unavailable")
)

// StoringClient скачивает байты артефакта по HTTP.
type StoringClient struct {
	baseURL string
	http    *http.Client
}

func NewStoring(baseURL string) *StoringClient {
	return &StoringClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 5 * time.Second},
	}
}

// Download получает содержимое артефакта из file-storing-service.
func (c *StoringClient) Download(ctx context.Context, artifactID string) ([]byte, error) {
	endpoint := c.baseURL + "/files/" + url.PathEscape(artifactID) + "/content"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return data, nil
}
