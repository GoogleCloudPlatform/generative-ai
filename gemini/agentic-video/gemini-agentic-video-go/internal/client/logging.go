// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package client

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// loggingTransport wraps a standard HTTP RoundTripper to emit structured debug logs
// for Gen AI API requests, response headers (TTFB), and full stream completion.
type loggingTransport struct {
	base   http.RoundTripper
	logger *slog.Logger
}

func newLoggingTransport(base http.RoundTripper, logger *slog.Logger) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &loggingTransport{
		base:   base,
		logger: logger,
	}
}

func (lt *loggingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	safeURL := sanitizeURL(req.URL)
	model := extractModelFromPath(req.URL)
	start := time.Now()

	lt.logger.Debug("http request start",
		"method", req.Method,
		"model", model,
		"url", safeURL,
	)

	resp, err := lt.base.RoundTrip(req)
	ttfb := time.Since(start)
	if err != nil {
		lt.logger.Error("http request error",
			"method", req.Method,
			"model", model,
			"url", safeURL,
			"duration", ttfb.Round(time.Millisecond).String(),
			"err", err,
		)
		return nil, err
	}

	attrs := []any{
		"method", req.Method,
		"model", model,
		"url", safeURL,
		"status", resp.StatusCode,
		"ttfb", ttfb.Round(time.Millisecond).String(),
		"content_type", resp.Header.Get("Content-Type"),
	}
	if reqID := resp.Header.Get("X-Goog-Request-Id"); reqID != "" {
		attrs = append(attrs, "request_id", reqID)
	}
	if traceID := resp.Header.Get("X-Debug-Tracking-Id"); traceID != "" {
		attrs = append(attrs, "tracking_id", traceID)
	}
	lt.logger.Debug("http response headers", attrs...)

	if resp.Body != nil {
		resp.Body = &loggingReadCloser{
			ReadCloser: resp.Body,
			logger:     lt.logger,
			method:     req.Method,
			model:      model,
			url:        safeURL,
			status:     resp.StatusCode,
			start:      start,
		}
	}

	return resp, nil
}

type loggingReadCloser struct {
	io.ReadCloser
	logger    *slog.Logger
	method    string
	model     string
	url       string
	status    int
	start     time.Time
	bytesRead int64
	logOnce   sync.Once
}

func (lr *loggingReadCloser) Read(p []byte) (int, error) {
	n, err := lr.ReadCloser.Read(p)
	lr.bytesRead += int64(n)
	if err != nil {
		lr.logCompletion(err)
	}
	return n, err
}

func (lr *loggingReadCloser) Close() error {
	err := lr.ReadCloser.Close()
	lr.logCompletion(err)
	return err
}

func (lr *loggingReadCloser) logCompletion(err error) {
	lr.logOnce.Do(func() {
		total := time.Since(lr.start).Round(time.Millisecond).String()
		if err != nil && !errors.Is(err, io.EOF) {
			lr.logger.Error("http response stream error",
				"method", lr.method,
				"model", lr.model,
				"url", lr.url,
				"status", lr.status,
				"bytes_read", lr.bytesRead,
				"duration", total,
				"err", err,
			)
			return
		}
		lr.logger.Debug("http response complete",
			"method", lr.method,
			"model", lr.model,
			"url", lr.url,
			"status", lr.status,
			"bytes_read", lr.bytesRead,
			"duration", total,
		)
	})
}

// sanitizeURL redacts sensitive query parameters such as API keys before logging.
func sanitizeURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	cloned := *u
	q := cloned.Query()
	for _, secretKey := range []string{"key", "api_key", "access_token"} {
		if q.Has(secretKey) {
			q.Set(secretKey, "REDACTED")
		}
	}
	cloned.RawQuery = q.Encode()
	return cloned.String()
}

// extractModelFromPath returns the Gemini model identifier from a Gen AI API URL path.
func extractModelFromPath(u *url.URL) string {
	if u == nil {
		return ""
	}
	_, after, ok := strings.Cut(u.Path, "/models/")
	if !ok {
		return ""
	}
	model, _, _ := strings.Cut(after, ":")
	model, _, _ = strings.Cut(model, "/")
	return model
}
