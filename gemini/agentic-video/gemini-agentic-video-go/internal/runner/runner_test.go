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

package runner

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/genai"
)

func TestParseThinkingLevel(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    genai.ThinkingLevel
		wantErr bool
	}{
		{name: "low_lowercase", input: "low", want: genai.ThinkingLevelLow},
		{name: "low_uppercase", input: "LOW", want: genai.ThinkingLevelLow},
		{name: "medium", input: "medium", want: genai.ThinkingLevelMedium},
		{name: "high", input: "high", want: genai.ThinkingLevelHigh},
		{name: "minimal", input: "minimal", want: genai.ThinkingLevelMinimal},
		{name: "unknown_fallback_medium", input: "unknown", want: genai.ThinkingLevelMedium, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseThinkingLevel(tt.input)
			if got != tt.want {
				t.Errorf("ParseThinkingLevel(%q) = %v, want %v", tt.input, got, tt.want)
			}
			_, err := ParseThinkingLevelE(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseThinkingLevelE(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
		})
	}
}

func TestValidateThinkingLevel(t *testing.T) {
	tests := []struct {
		name    string
		modelID string
		level   genai.ThinkingLevel
		wantErr bool
	}{
		{name: "argon_medium_ok", modelID: "gemini-4-argon", level: genai.ThinkingLevelMedium, wantErr: false},
		{name: "argon_minimal_rejected", modelID: "gemini-4-argon", level: genai.ThinkingLevelMinimal, wantErr: true},
		{name: "carbon_medium_ok", modelID: "gemini-4-carbon", level: genai.ThinkingLevelMedium, wantErr: false},
		{name: "carbon_minimal_rejected", modelID: "gemini-4-carbon", level: genai.ThinkingLevelMinimal, wantErr: true},
		{name: "neon_medium_ok", modelID: "gemini-4-neon", level: genai.ThinkingLevelMedium, wantErr: false},
		{name: "neon_minimal_rejected", modelID: "gemini-4-neon", level: genai.ThinkingLevelMinimal, wantErr: true},
		{name: "hydrogen_minimal_ok", modelID: "gemini-4-hydrogen", level: genai.ThinkingLevelMinimal, wantErr: false},
		{name: "3.8_minimal_rejected", modelID: "gemini-3.8-flash", level: genai.ThinkingLevelMinimal, wantErr: true},
		{name: "3.5_lite_minimal_ok", modelID: "gemini-3.5-flash-lite", level: genai.ThinkingLevelMinimal, wantErr: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateThinkingLevel(tt.modelID, tt.level)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateThinkingLevel(%q, %q) error = %v, wantErr %v", tt.modelID, tt.level, err, tt.wantErr)
			}
		})
	}
}

func TestParseProcessingMode(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    genai.MediaProcessing
		wantErr bool
	}{
		{name: "agentic_lowercase", input: "agentic", want: genai.MediaProcessingAgentic},
		{name: "agentic_uppercase", input: "AGENTIC", want: genai.MediaProcessingAgentic},
		{name: "static_lowercase", input: "static", want: genai.MediaProcessingStatic},
		{name: "static_uppercase", input: "STATIC", want: genai.MediaProcessingStatic},
		{name: "fallback_agentic", input: "anything_else", want: genai.MediaProcessingAgentic, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseProcessingMode(tt.input)
			if got != tt.want {
				t.Errorf("ParseProcessingMode(%q) = %v, want %v", tt.input, got, tt.want)
			}
			_, err := ParseProcessingModeE(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseProcessingModeE(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
		})
	}
}

func TestNormalizeVideoURI(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "https_storage_googleapis",
			input: "https://storage.googleapis.com/generativeai-downloads/videos/Jukin_Trailcam_Videounderstanding.mp4",
			want:  "gs://generativeai-downloads/videos/Jukin_Trailcam_Videounderstanding.mp4",
		},
		{
			name:  "https_storage_cloud_google",
			input: "https://storage.cloud.google.com/my-bucket/clip.mp4",
			want:  "gs://my-bucket/clip.mp4",
		},
		{
			name:  "native_gs_unchanged",
			input: "gs://my-bucket/clip.mp4",
			want:  "gs://my-bucket/clip.mp4",
		},
		{
			name:  "youtube_url_unchanged",
			input: "https://www.youtube.com/watch?v=LzExSq9DU9w",
			want:  "https://www.youtube.com/watch?v=LzExSq9DU9w",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NormalizeVideoURI(tt.input); got != tt.want {
				t.Errorf("NormalizeVideoURI(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestExtractModelTurnContentAndDetails(t *testing.T) {
	callSignature := []byte("call-signature")
	resultSignature := []byte("result-signature")
	finalSignature := []byte("final-signature")

	resp := &genai.GenerateContentResponse{
		Candidates: []*genai.Candidate{
			{
				Content: &genai.Content{
					Role: genai.RoleModel,
					Parts: []*genai.Part{
						{Text: "Step 1 reasoning", Thought: true},
						{ThoughtSignature: callSignature},
						{ThoughtSignature: resultSignature},
						{Text: "Step 2 reasoning", Thought: true},
						{Text: "Final synthesized answer", ThoughtSignature: finalSignature},
					},
				},
			},
		},
	}

	thoughts, hops := extractResponseDetails(resp, genai.MediaProcessingAgentic)
	if len(thoughts) != 2 {
		t.Fatalf("extractResponseDetails(resp, AGENTIC) len(thoughts) = %d, want 2", len(thoughts))
	}
	if hops != 1 {
		t.Errorf("extractResponseDetails(resp, AGENTIC) toolHops = %d, want 1", hops)
	}

	_, staticHops := extractResponseDetails(resp, genai.MediaProcessingStatic)
	if staticHops != 0 {
		t.Errorf("extractResponseDetails(resp, STATIC) toolHops = %d, want 0", staticHops)
	}

	turnContent := ExtractModelTurnContent(resp)
	if len(turnContent.Parts) != 1 {
		t.Fatalf("len(turnContent.Parts) = %d, want 1", len(turnContent.Parts))
	}
	if turnContent.Parts[0].Text != "Final synthesized answer" {
		t.Errorf("turnContent.Parts[0].Text = %q, want %q", turnContent.Parts[0].Text, "Final synthesized answer")
	}
	if !bytes.Equal(turnContent.Parts[0].ThoughtSignature, finalSignature) {
		t.Errorf("turnContent.Parts[0].ThoughtSignature = %q, want %q", turnContent.Parts[0].ThoughtSignature, finalSignature)
	}
}

func TestBenchmarkResultStruct(t *testing.T) {
	res := BenchmarkResult{
		AgenticResult: &Result{
			Title: "Agentic",
			Mode:  genai.MediaProcessingAgentic,
		},
		StaticResult: &Result{
			Title: "Static",
			Mode:  genai.MediaProcessingStatic,
		},
	}

	if res.AgenticResult.Mode != genai.MediaProcessingAgentic {
		t.Errorf("BenchmarkResult.AgenticResult.Mode = %q, want %q", res.AgenticResult.Mode, genai.MediaProcessingAgentic)
	}
	if res.StaticResult.Mode != genai.MediaProcessingStatic {
		t.Errorf("BenchmarkResult.StaticResult.Mode = %q, want %q", res.StaticResult.Mode, genai.MediaProcessingStatic)
	}
}

func TestExtractThoughtHeadline(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "empty",
			input: "   ",
			want:  "",
		},
		{
			name:  "latest_bold_heading",
			input: "**Scanning transcript**\nLooking at intro.\n\n**Checking revenue slides**\nInspecting 24:51.",
			want:  "Checking revenue slides",
		},
		{
			name:  "plain_first_line",
			input: "\nInspecting the opening 30 seconds\nSecond line details",
			want:  "Inspecting the opening 30 seconds",
		},
		{
			name:  "truncates_long_heading",
			input: "**" + "This is an extraordinarily long reasoning headline that exceeds fifty six runes" + "**",
			want:  "This is an extraordinarily long reasoning headline that…",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := extractThoughtHeadline(tt.input); got != tt.want {
				t.Errorf("extractThoughtHeadline(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestStreamAccumulator_TrailingThoughtSignatureNotCountedAsHop(t *testing.T) {
	sigChunk := func(sig string) *genai.GenerateContentResponse {
		return &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{{
				Content: &genai.Content{
					Parts: []*genai.Part{{ThoughtSignature: []byte(sig)}},
				},
			}},
		}
	}
	textChunk := func(text string, thought bool) *genai.GenerateContentResponse {
		return &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{{
				Content: &genai.Content{
					Parts: []*genai.Part{{Text: text, Thought: thought}},
				},
			}},
		}
	}

	t.Run("agentic_ignores_post_answer_signature", func(t *testing.T) {
		var phases []string
		acc := newStreamAccumulator("gemini-4-hydrogen", genai.MediaProcessingAgentic, func(p StreamProgress) {
			phases = append(phases, p.Phase)
		}, nil)

		// Two real load_video hops (4 signature parts: call+result x 2)
		acc.consume(sigChunk("call-1"), nil)
		acc.consume(sigChunk("result-1"), nil)
		acc.consume(textChunk("**Inspecting clips**\nReviewing timestamps.", true), nil)
		acc.consume(sigChunk("call-2"), nil)
		acc.consume(sigChunk("result-2"), nil)
		// Final answer followed by turn-closing ThoughtSignature chunk
		acc.consume(textChunk("Revenue was $119.8B.", false), nil)
		acc.consume(sigChunk("closing-signature"), nil)

		result := acc.finish()
		if result.ToolHops != 2 {
			t.Errorf("streamAccumulator(AGENTIC).ToolHops = %d, want 2", result.ToolHops)
		}
		if result.Text != "Revenue was $119.8B." {
			t.Errorf("streamAccumulator(AGENTIC).Text = %q, want %q", result.Text, "Revenue was $119.8B.")
		}
		if len(phases) == 0 || phases[len(phases)-1] != "streaming" {
			t.Errorf("streamAccumulator(AGENTIC) final progress phase = %v, want last phase %q", phases, "streaming")
		}
	})

	t.Run("static_never_counts_tool_hops", func(t *testing.T) {
		var phases []string
		acc := newStreamAccumulator("gemini-4-hydrogen", genai.MediaProcessingStatic, func(p StreamProgress) {
			phases = append(phases, p.Phase)
		}, nil)

		acc.consume(textChunk("**Analyzing video**\nFull 1 FPS frames.", true), nil)
		acc.consume(textChunk("Summary text.", false), nil)
		acc.consume(sigChunk("closing-signature"), nil)

		result := acc.finish()
		if result.ToolHops != 0 {
			t.Errorf("streamAccumulator(STATIC).ToolHops = %d, want 0", result.ToolHops)
		}
		for _, phase := range phases {
			if phase == "loading_video" {
				t.Errorf("streamAccumulator(STATIC) emitted %q phase, want none; phases = %v", "loading_video", phases)
			}
		}
	})
}

func TestBenchmarkResultsMarshalJSONErrors(t *testing.T) {
	modelRes := ModelBenchmarkResult{
		ModelID:  "gemini-test",
		Error:    errors.New("404 model not found"),
		Duration: 2 * time.Second,
	}
	modelBytes, err := json.Marshal(modelRes)
	if err != nil {
		t.Fatalf("json.Marshal(ModelBenchmarkResult) error = %v, want nil", err)
	}
	var gotModel map[string]any
	if err := json.Unmarshal(modelBytes, &gotModel); err != nil {
		t.Fatalf("json.Unmarshal(modelBytes) error = %v, want nil", err)
	}
	if diff := cmp.Diff("404 model not found", gotModel["Error"]); diff != "" {
		t.Errorf("ModelBenchmarkResult JSON Error field diff (-want +got):\n%s", diff)
	}

	benchRes := BenchmarkResult{
		AgenticResult:  &Result{Mode: genai.MediaProcessingAgentic},
		StaticError:    errors.New("context deadline exceeded"),
		TotalWallClock: 5 * time.Second,
	}
	benchBytes, err := json.Marshal(benchRes)
	if err != nil {
		t.Fatalf("json.Marshal(BenchmarkResult) error = %v, want nil", err)
	}
	var gotBench map[string]any
	if err := json.Unmarshal(benchBytes, &gotBench); err != nil {
		t.Fatalf("json.Unmarshal(benchBytes) error = %v, want nil", err)
	}
	if gotBench["AgenticError"] != nil {
		t.Errorf("BenchmarkResult JSON AgenticError = %v, want nil", gotBench["AgenticError"])
	}
	if diff := cmp.Diff("context deadline exceeded", gotBench["StaticError"]); diff != "" {
		t.Errorf("BenchmarkResult JSON StaticError diff (-want +got):\n%s", diff)
	}
}
