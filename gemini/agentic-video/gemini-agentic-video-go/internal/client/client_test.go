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
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestResolveLocation(t *testing.T) {
	tests := []struct {
		name      string
		flagVal   string
		envLoc    string
		envRegion string
		want      string
	}{
		{
			name:    "flag_provided",
			flagVal: "us-central1",
			want:    "us-central1",
		},
		{
			name:    "env_location_set",
			flagVal: "",
			envLoc:  "europe-west1",
			want:    "europe-west1",
		},
		{
			name:      "env_region_set",
			flagVal:   "",
			envRegion: "asia-east1",
			want:      "asia-east1",
		},
		{
			name:    "fallback_to_global",
			flagVal: "",
			want:    "global",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GOOGLE_CLOUD_LOCATION", tt.envLoc)
			t.Setenv("GOOGLE_CLOUD_REGION", tt.envRegion)

			got := ResolveLocation(tt.flagVal)
			if got != tt.want {
				t.Errorf("ResolveLocation(%q) = %q, want %q", tt.flagVal, got, tt.want)
			}
		})
	}
}

func TestResolveProject(t *testing.T) {
	tests := []struct {
		name       string
		flagVal    string
		envProject string
		want       string
	}{
		{
			name:    "flag_provided",
			flagVal: "custom-project",
			want:    "custom-project",
		},
		{
			name:       "env_project_set",
			flagVal:    "",
			envProject: "env-project",
			want:       "env-project",
		},
		{
			name:       "placeholder_flag_uses_env",
			flagVal:    "[your-project-id]",
			envProject: "env-project",
			want:       "env-project",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GOOGLE_CLOUD_PROJECT", tt.envProject)

			got := ResolveProject(tt.flagVal)
			if got != tt.want {
				t.Errorf("ResolveProject(%q) = %q, want %q", tt.flagVal, got, tt.want)
			}
		})
	}
}

func TestNewClient_BackendValidation(t *testing.T) {
	ctx := t.Context()

	tests := []struct {
		name string
		cfg  Config
	}{
		{
			name: "enterprise_missing_project",
			cfg:  Config{Backend: "enterprise", Project: ""},
		},
		{
			name: "vertex_missing_project",
			cfg:  Config{Backend: "vertex", Project: ""},
		},
		{
			name: "gemini_missing_api_key",
			cfg:  Config{Backend: "gemini", APIKey: ""},
		},
		{
			name: "unsupported_backend",
			cfg:  Config{Backend: "unsupported"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GEMINI_API_KEY", "")
			t.Setenv("GOOGLE_API_KEY", "")

			_, err := New(ctx, tt.cfg)
			if err == nil {
				t.Errorf("New(ctx, %+v) error = nil, want non-nil error", tt.cfg)
			}
		})
	}
}

func TestSanitizeURL(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "redacts_api_key_query",
			input: "https://generativelanguage.googleapis.com/v1beta/models/gemini-4-neon:streamGenerateContent?alt=sse&key=secret123",
			want:  "https://generativelanguage.googleapis.com/v1beta/models/gemini-4-neon:streamGenerateContent?alt=sse&key=REDACTED",
		},
		{
			name:  "preserves_non_secret_params",
			input: "https://aiplatform.googleapis.com/v1/projects/p/locations/global/publishers/google/models/gemini-4-argon:streamGenerateContent?alt=sse",
			want:  "https://aiplatform.googleapis.com/v1/projects/p/locations/global/publishers/google/models/gemini-4-argon:streamGenerateContent?alt=sse",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed, err := url.Parse(tt.input)
			if err != nil {
				t.Fatalf("url.Parse(%q) error = %v", tt.input, err)
			}
			if got := sanitizeURL(parsed); got != tt.want {
				t.Errorf("sanitizeURL(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestExtractModelFromPath(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "vertex_stream_path",
			input: "https://aiplatform.googleapis.com/v1/projects/p/locations/global/publishers/google/models/gemini-4-argon:streamGenerateContent",
			want:  "gemini-4-argon",
		},
		{
			name:  "gemini_api_generate_path",
			input: "https://generativelanguage.googleapis.com/v1beta/models/gemini-4-neon:generateContent",
			want:  "gemini-4-neon",
		},
		{
			name:  "no_models_segment",
			input: "https://example.com/healthz",
			want:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed, err := url.Parse(tt.input)
			if err != nil {
				t.Fatalf("url.Parse(%q) error = %v", tt.input, err)
			}
			if got := extractModelFromPath(parsed); got != tt.want {
				t.Errorf("extractModelFromPath(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestLoggingTransport(t *testing.T) {
	stub := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header: http.Header{
				"Content-Type":      []string{"text/event-stream"},
				"X-Goog-Request-Id": []string{"req-test-123"},
			},
			Body: io.NopCloser(strings.NewReader("data: ok\n\n")),
		}, nil
	})

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	httpClient := &http.Client{
		Transport: newLoggingTransport(stub, logger),
	}

	reqURL := "https://generativelanguage.googleapis.com/v1/models/gemini-4-argon:streamGenerateContent?alt=sse&key=super-secret"
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, reqURL, nil)
	if err != nil {
		t.Fatalf("http.NewRequestWithContext(%q) error = %v", reqURL, err)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("httpClient.Do(%q) error = %v", reqURL, err)
	}
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	logged := buf.String()
	for _, want := range []string{"http request start", "http response headers", "http response complete", "model=gemini-4-argon", "request_id=req-test-123", "key=REDACTED"} {
		if !strings.Contains(logged, want) {
			t.Errorf("loggingTransport output missing %q; output:\n%s", want, logged)
		}
	}
	if strings.Contains(logged, "super-secret") {
		t.Errorf("loggingTransport leaked secret API key in logs:\n%s", logged)
	}
}
