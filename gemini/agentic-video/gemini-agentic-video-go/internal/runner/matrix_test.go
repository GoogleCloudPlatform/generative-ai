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
	"testing"

	"google.golang.org/genai"
)

func TestValidateMatrixRequest(t *testing.T) {
	validScenario := MatrixScenario{
		ID:            4,
		Name:          "shorts",
		Title:         "YouTube Short",
		VideoURI:      "https://www.youtube.com/shorts/y-mrGw1wW8E",
		Prompt:        "Explain this video",
		ThinkingLevel: genai.ThinkingLevelMedium,
	}

	tests := []struct {
		name    string
		req     MatrixRequest
		wantErr bool
	}{
		{
			name: "valid_default_runs",
			req: MatrixRequest{
				Models:    []string{"gemini-3.8-flash", "gemini-4-hydrogen"},
				Scenarios: []MatrixScenario{validScenario},
			},
			wantErr: false,
		},
		{
			name: "missing_models",
			req: MatrixRequest{
				Scenarios: []MatrixScenario{validScenario},
			},
			wantErr: true,
		},
		{
			name: "missing_scenarios",
			req: MatrixRequest{
				Models: []string{"gemini-4-hydrogen"},
			},
			wantErr: true,
		},
		{
			name: "negative_runs",
			req: MatrixRequest{
				Models:    []string{"gemini-4-hydrogen"},
				Scenarios: []MatrixScenario{validScenario},
				Runs:      -1,
			},
			wantErr: true,
		},
		{
			name: "unsupported_minimal_thinking_rejected",
			req: MatrixRequest{
				Models: []string{"gemini-4-argon"},
				Scenarios: []MatrixScenario{{
					ID:            4,
					Name:          "shorts",
					ThinkingLevel: genai.ThinkingLevelMinimal,
				}},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateMatrixRequest(tt.req)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateMatrixRequest(%+v) error = %v, wantErr %v", tt.req, err, tt.wantErr)
			}
		})
	}
}
