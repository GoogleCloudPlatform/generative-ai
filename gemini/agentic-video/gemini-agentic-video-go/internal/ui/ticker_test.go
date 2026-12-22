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

package ui

import (
	"errors"
	"testing"
	"time"

	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/runner"
	"google.golang.org/genai"
)

func TestBenchmarkTrackerLifecycle(t *testing.T) {
	tracker := NewBenchmarkTracker()
	if tracker == nil {
		t.Fatalf("NewBenchmarkTracker() = nil, want valid tracker")
	}

	// Test non-TTY mode
	tracker.isTTY = false
	tracker.Start()

	tracker.UpdateProgress(runner.StreamProgress{
		ModelID:       "gemini-4-hydrogen",
		Mode:          genai.MediaProcessingAgentic,
		Phase:         "thinking",
		ToolHops:      1,
		LatestThought: "Scanning transcript",
	})
	tracker.UpdateProgress(runner.StreamProgress{
		ModelID: "gemini-4-hydrogen",
		Mode:    genai.MediaProcessingStatic,
		Phase:   "streaming",
	})

	// Simulate Agentic finish
	aRes := &runner.Result{
		Title:    "Agentic Run",
		Duration: 15 * time.Second,
		Usage: &genai.GenerateContentResponseUsageMetadata{
			TotalTokenCount: 8000,
		},
	}
	tracker.Update(true, false, aRes, nil, nil, nil)

	// Simulate Static finish
	sRes := &runner.Result{
		Title:    "Static Run",
		Duration: 45 * time.Second,
		Usage: &genai.GenerateContentResponseUsageMetadata{
			TotalTokenCount: 180000,
		},
	}
	tracker.Update(true, true, aRes, sRes, nil, nil)
	tracker.Stop()
}

func TestBenchmarkTrackerErrorAndNilResultSafety(t *testing.T) {
	tracker := NewBenchmarkTracker()
	tracker.isTTY = false
	tracker.Start()

	// Passing nil results with errors in non-TTY mode must not panic
	tracker.Update(true, true, nil, nil, errors.New("agentic failed"), errors.New("static failed"))
	tracker.Stop()
}

func TestBenchmarkTrackerFormatElapsed(t *testing.T) {
	dur := 65400 * time.Millisecond
	got := FormatElapsed(dur)
	want := "01:05.4"
	if got != want {
		t.Errorf("FormatElapsed(%v) = %q, want %q", dur, got, want)
	}
}

func TestMultiModelTrackerLifecycle(t *testing.T) {
	models := []string{"gemini-3.5-flash-lite", "gemini-4-hydrogen", "gemini-3.8-flash", "gemini-4-argon", "gemini-4-carbon", "gemini-4-neon"}
	tracker := NewMultiModelTracker(models)
	if tracker == nil {
		t.Fatalf("NewMultiModelTracker(%v) = nil, want valid tracker", models)
	}

	tracker.isTTY = false
	tracker.Start()

	// Stream live progress milestones before completion
	tracker.UpdateProgress(runner.StreamProgress{
		ModelID:       "gemini-4-argon",
		Mode:          genai.MediaProcessingAgentic,
		Phase:         "loading_video",
		ToolHops:      1,
		LatestThought: "Checking revenue slides",
	})
	tracker.UpdateProgress(runner.StreamProgress{
		ModelID:       "gemini-4-argon",
		Mode:          genai.MediaProcessingAgentic,
		Phase:         "thinking",
		ToolHops:      2,
		LatestThought: "Verifying Q4 cloud backlog",
	})
	tracker.UpdateProgress(runner.StreamProgress{
		ModelID:   "gemini-4-argon",
		Mode:      genai.MediaProcessingAgentic,
		Phase:     "streaming",
		ToolHops:  2,
		TextChars: 320,
	})

	// Update first model
	tracker.Update("gemini-3.8-flash", true, &runner.Result{
		Title:    "gemini-3.8-flash",
		Duration: 12 * time.Second,
		Usage: &genai.GenerateContentResponseUsageMetadata{
			TotalTokenCount: 7500,
		},
	}, nil)

	// Update second model
	tracker.Update("gemini-4-argon", true, &runner.Result{
		Title:    "gemini-4-argon",
		Duration: 16 * time.Second,
		Usage: &genai.GenerateContentResponseUsageMetadata{
			TotalTokenCount: 6822,
		},
	}, nil)

	// Update third model
	tracker.Update("gemini-4-hydrogen", true, &runner.Result{
		Title:    "gemini-4-hydrogen",
		Duration: 18 * time.Second,
		Usage: &genai.GenerateContentResponseUsageMetadata{
			TotalTokenCount: 8200,
		},
	}, nil)

	// Update fourth model with nil result & error
	tracker.Update("gemini-3.5-flash-lite", true, nil, errors.New("deadline exceeded"))

	tracker.Stop()
}

func TestFormatProgressStatus(t *testing.T) {
	tests := []struct {
		name     string
		progress runner.StreamProgress
		want     string
	}{
		{
			name:     "fallback_when_empty",
			progress: runner.StreamProgress{},
			want:     "default",
		},
		{
			name:     "connecting",
			progress: runner.StreamProgress{Phase: "connecting"},
			want:     "connecting & analyzing prompt...",
		},
		{
			name:     "loading_video_with_hops",
			progress: runner.StreamProgress{Phase: "loading_video", ToolHops: 2},
			want:     "hop 2 • loading video chunks...",
		},
		{
			name:     "thinking_with_headline",
			progress: runner.StreamProgress{Phase: "thinking", ToolHops: 1, LatestThought: "Scanning revenue slides"},
			want:     "hop 1 • thinking: Scanning revenue slides",
		},
		{
			name:     "streaming_answer",
			progress: runner.StreamProgress{Phase: "streaming", ToolHops: 2, TextChars: 512},
			want:     "streaming answer (512 chars, 2 hops)...",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatProgressStatus(tt.progress, "default"); got != tt.want {
				t.Errorf("formatProgressStatus(%+v, %q) = %q, want %q", tt.progress, "default", got, tt.want)
			}
		})
	}
}
