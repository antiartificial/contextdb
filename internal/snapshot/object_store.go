package snapshot

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ObjectStoreOptions configures HTTP/S3-compatible snapshot upload and download.
type ObjectStoreOptions struct {
	BearerToken string
	Headers     map[string]string
	HTTPClient  *http.Client
}

func (o ObjectStoreOptions) client() *http.Client {
	if o.HTTPClient != nil {
		return o.HTTPClient
	}
	return &http.Client{Timeout: 60 * time.Second}
}

// UploadObject streams NDJSON snapshot bytes to a presigned S3/GCS or HTTP PUT URL.
func UploadObject(ctx context.Context, targetURL string, data []byte, opts ObjectStoreOptions) error {
	targetURL = strings.TrimSpace(targetURL)
	if targetURL == "" {
		return fmt.Errorf("upload url is required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, targetURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-ndjson")
	if opts.BearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+opts.BearerToken)
	}
	for k, v := range opts.Headers {
		req.Header.Set(k, v)
	}
	resp, err := opts.client().Do(req)
	if err != nil {
		return fmt.Errorf("upload snapshot object: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("upload snapshot object status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

// DownloadObject fetches NDJSON snapshot bytes from a presigned S3/GCS or HTTP GET URL.
func DownloadObject(ctx context.Context, sourceURL string, opts ObjectStoreOptions) ([]byte, error) {
	sourceURL = strings.TrimSpace(sourceURL)
	if sourceURL == "" {
		return nil, fmt.Errorf("download url is required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
	if err != nil {
		return nil, err
	}
	if opts.BearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+opts.BearerToken)
	}
	for k, v := range opts.Headers {
		req.Header.Set(k, v)
	}
	resp, err := opts.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("download snapshot object: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("download snapshot object status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return io.ReadAll(resp.Body)
}
