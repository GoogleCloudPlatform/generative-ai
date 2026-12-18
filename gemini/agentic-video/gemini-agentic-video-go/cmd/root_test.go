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

package cmd

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestSubcommandRegistrationAndA2AMetadata(t *testing.T) {
	if RootCmd.Example == "" {
		t.Errorf("RootCmd.Example is empty; want A2A example documentation")
	}
	if RootCmd.PersistentFlags().Lookup("json") == nil {
		t.Errorf("RootCmd missing persistent --json flag")
	}
	if RootCmd.PersistentFlags().Lookup("timeout") == nil {
		t.Errorf("RootCmd missing persistent --timeout flag")
	}
	if RootCmd.PersistentFlags().Lookup("debug") == nil {
		t.Errorf("RootCmd missing persistent --debug flag")
	}
	if RootCmd.PersistentFlags().Lookup("log-file") == nil {
		t.Errorf("RootCmd missing persistent --log-file flag")
	}
	if compareCmd.Flags().Lookup("stream") == nil {
		t.Errorf("compareCmd missing --stream flag")
	}

	subcommands := []string{"example", "run", "compare", "multivideo", "multiturn", "models", "probe", "matrix"}

	for _, sub := range subcommands {
		cmd, _, err := RootCmd.Find([]string{sub})
		if err != nil {
			t.Errorf("RootCmd.Find(%q) error = %v, want nil", sub, err)
			continue
		}
		if cmd == nil || cmd.Name() != sub {
			t.Errorf("RootCmd.Find(%q) = %v, want command with name %q", sub, cmd, sub)
			continue
		}
		if cmd.GroupID == "" {
			t.Errorf("command %q has empty GroupID; want logical command group", sub)
		}
		if cmd.Short == "" || cmd.Long == "" || cmd.Example == "" {
			t.Errorf("command %q missing Short/Long/Example documentation", sub)
		}
	}
}

func TestRunCommandRequiredFlags(t *testing.T) {
	cmd, _, err := RootCmd.Find([]string{"run"})
	if err != nil {
		t.Fatalf("RootCmd.Find(%q) error = %v, want nil", "run", err)
	}
	if err := cmd.ParseFlags([]string{}); err != nil {
		t.Fatalf("cmd.ParseFlags(nil) error = %v, want nil", err)
	}
	if err := cmd.ValidateRequiredFlags(); err == nil {
		t.Errorf("runCmd.ValidateRequiredFlags() with missing --video = nil, want non-nil error")
	}

	prevURI := runVideoURI
	t.Cleanup(func() { runVideoURI = prevURI })
	runVideoURI = ""
	if err := runCmd.RunE(runCmd, nil); err == nil {
		t.Errorf("runCmd.RunE(runCmd, nil) with empty video URI = nil, want non-nil error")
	}
}

func TestResolveModelsList(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{name: "empty", input: "", want: nil},
		{name: "alias_flash", input: "flash", want: []string{"gemini-3.8-flash", "gemini-4-hydrogen", "gemini-helium"}},
		{name: "alias_4", input: "4", want: []string{"gemini-4-hydrogen", "gemini-4-argon", "gemini-4-carbon", "gemini-4-neon"}},
		{name: "alias_gemini_4", input: "gemini-4", want: []string{"gemini-4-hydrogen", "gemini-4-argon", "gemini-4-carbon", "gemini-4-neon"}},
		{name: "alias_all", input: "all", want: []string{"gemini-3.8-flash", "gemini-4-hydrogen", "gemini-4-argon", "gemini-4-carbon", "gemini-4-neon", "gemini-helium"}},
		{name: "alias_helium", input: "helium", want: []string{"gemini-helium"}},
		{name: "shorthands_4_series", input: "hydrogen,argon,carbon,neon", want: []string{"gemini-4-hydrogen", "gemini-4-argon", "gemini-4-carbon", "gemini-4-neon"}},
		{name: "lite_and_3.8", input: "lite,3.8", want: []string{"gemini-3.5-flash-lite", "gemini-3.8-flash"}},
		{name: "deduplicates_overlapping_aliases", input: "4,argon,neon", want: []string{"gemini-4-hydrogen", "gemini-4-argon", "gemini-4-carbon", "gemini-4-neon"}},
		{name: "full_model_ids", input: "gemini-4-hydrogen,gemini-3.8-flash,gemini-4-carbon,gemini-4-neon", want: []string{"gemini-4-hydrogen", "gemini-3.8-flash", "gemini-4-carbon", "gemini-4-neon"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolveModelsList(tt.input)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("resolveModelsList(%q) diff (-want +got):\n%s", tt.input, diff)
			}
		})
	}
}

func TestMatrixConflictingFlags(t *testing.T) {
	prevJSON := jsonFlag
	prevMD := matrixMarkdown
	t.Cleanup(func() {
		jsonFlag = prevJSON
		matrixMarkdown = prevMD
	})

	jsonFlag = true
	matrixMarkdown = true
	if err := matrixCmd.RunE(matrixCmd, nil); err == nil {
		t.Errorf("matrixCmd.RunE() with both --json and --markdown = nil, want error")
	}
}
