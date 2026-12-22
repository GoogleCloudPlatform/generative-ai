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

package models

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestResolve(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{name: "empty", input: "", want: nil},
		{name: "whitespace_only", input: "  ,  ", want: nil},
		{name: "alias_flash", input: "flash", want: []string{"gemini-3.8-flash", "gemini-4-hydrogen", "gemini-helium"}},
		{name: "alias_4", input: "4", want: []string{"gemini-4-hydrogen", "gemini-4-argon", "gemini-4-carbon", "gemini-4-neon"}},
		{name: "alias_gemini_4", input: "gemini-4", want: []string{"gemini-4-hydrogen", "gemini-4-argon", "gemini-4-carbon", "gemini-4-neon"}},
		{name: "alias_all", input: "all", want: []string{"gemini-3.8-flash", "gemini-4-hydrogen", "gemini-4-argon", "gemini-4-carbon", "gemini-4-neon", "gemini-helium"}},
		{name: "shorthands_4_series", input: "hydrogen,argon,carbon,neon", want: []string{"gemini-4-hydrogen", "gemini-4-argon", "gemini-4-carbon", "gemini-4-neon"}},
		{name: "alias_helium", input: "helium", want: []string{"gemini-helium"}},
		{name: "lite_and_3.8", input: "lite,3.8", want: []string{"gemini-3.5-flash-lite", "gemini-3.8-flash"}},
		{name: "deduplicates_overlapping_aliases", input: "4,argon,neon", want: []string{"gemini-4-hydrogen", "gemini-4-argon", "gemini-4-carbon", "gemini-4-neon"}},
		{name: "full_model_ids", input: "gemini-4-hydrogen,gemini-3.8-flash,gemini-4-carbon,gemini-4-neon", want: []string{"gemini-4-hydrogen", "gemini-3.8-flash", "gemini-4-carbon", "gemini-4-neon"}},
		{name: "ad_hoc_model_passthrough", input: "4,gemini-preview-custom", want: []string{"gemini-4-hydrogen", "gemini-4-argon", "gemini-4-carbon", "gemini-4-neon", "gemini-preview-custom"}},
		{name: "empty_experimental_group_skipped", input: "exp", want: nil},
		{name: "all_plus_exp_returns_all_when_no_exp", input: "all+exp", want: []string{"gemini-3.8-flash", "gemini-4-hydrogen", "gemini-4-argon", "gemini-4-carbon", "gemini-4-neon", "gemini-helium"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Resolve(tt.input)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("Resolve(%q) diff (-want +got):\n%s", tt.input, diff)
			}
		})
	}
}

func TestCanonicalID(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "alias", input: "neon", want: "gemini-4-neon"},
		{name: "uppercase_alias", input: "HYDROGEN", want: "gemini-4-hydrogen"},
		{name: "canonical_id", input: "gemini-4-argon", want: "gemini-4-argon"},
		{name: "unregistered_passthrough", input: " gemini-custom-preview ", want: "gemini-custom-preview"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CanonicalID(tt.input); got != tt.want {
				t.Errorf("CanonicalID(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestSupportsMinimalThinking(t *testing.T) {
	tests := []struct {
		name    string
		modelID string
		want    bool
	}{
		{name: "hydrogen_supported", modelID: "gemini-4-hydrogen", want: true},
		{name: "hydrogen_alias_supported", modelID: "hydrogen", want: true},
		{name: "helium_supported", modelID: "gemini-helium", want: true},
		{name: "helium_alias_supported", modelID: "helium", want: true},
		{name: "lite_supported", modelID: "gemini-3.5-flash-lite", want: true},
		{name: "argon_unsupported", modelID: "gemini-4-argon", want: false},
		{name: "argon_versioned_unsupported", modelID: "gemini-4-argon-001", want: false},
		{name: "carbon_unsupported", modelID: "gemini-4-carbon", want: false},
		{name: "neon_unsupported", modelID: "gemini-4-neon", want: false},
		{name: "flash_3_8_unsupported", modelID: "gemini-3.8-flash", want: false},
		{name: "unknown_model_permissive", modelID: "gemini-new-release", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SupportsMinimalThinking(tt.modelID); got != tt.want {
				t.Errorf("SupportsMinimalThinking(%q) = %v, want %v", tt.modelID, got, tt.want)
			}
		})
	}
}

func TestIconAndSummary(t *testing.T) {
	if got := Icon("gemini-4-neon"); got != "✨" {
		t.Errorf("Icon(%q) = %q, want %q", "gemini-4-neon", got, "✨")
	}
	if got := Icon("gemini-4-hydrogen-preview"); got != "⚡" {
		t.Errorf("Icon(%q) = %q, want %q", "gemini-4-hydrogen-preview", got, "⚡")
	}
	if got := Icon("gemini-unknown"); got != DefaultIcon {
		t.Errorf("Icon(%q) = %q, want %q", "gemini-unknown", got, DefaultIcon)
	}

	summary := SupportedIDsSummary()
	for _, want := range []string{"gemini-4-hydrogen", "gemini-4-argon", "gemini-4-carbon", "gemini-4-neon", "gemini-helium", "gemini-3.8-flash", "gemini-3.5-flash-lite"} {
		if !strings.Contains(summary, want) {
			t.Errorf("SupportedIDsSummary() = %q, want to contain %q", summary, want)
		}
	}
}

func TestAllReturnsIsolatedCopies(t *testing.T) {
	specs := All()
	if len(specs) == 0 {
		t.Fatalf("All() returned empty slice, want registered models")
	}
	originalAlias := specs[0].Aliases[0]
	specs[0].Aliases[0] = "mutated"

	fresh := All()
	if fresh[0].Aliases[0] != originalAlias {
		t.Errorf("All()[0].Aliases[0] after mutating previous copy = %q, want %q", fresh[0].Aliases[0], originalAlias)
	}
}
