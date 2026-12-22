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
	"fmt"

	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/models"
	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/ui"
	"github.com/spf13/cobra"
)

var modelsGroupFilter string

// modelsCmd represents the models command.
var modelsCmd = &cobra.Command{
	Use:     "models",
	GroupID: groupBenchmarking,
	Short:   "List registered Gemini models, aliases, groups, and capabilities",
	Long: `Displays the central registry of Gemini models configured for Agentic Video
understanding, including shorthand aliases, benchmark group memberships
('all', '4', 'flash', 'exp'), and minimal-thinking support.

Any unregistered or newly released model ID can still be passed directly
via --model or --models without modifying the registry.`,
	Example: `  # List all registered models and group aliases
  gemini-agentic-video-go models

  # Filter to the Gemini 4 series group
  gemini-agentic-video-go models --group 4

  # Emit structured JSON for automated pipelines / agents
  gemini-agentic-video-go models --json`,
	RunE: func(cmd *cobra.Command, args []string) error {
		specs := models.ByGroup(modelsGroupFilter)
		if jsonFlag {
			return writeJSON(specs)
		}
		fmt.Println(ui.RenderModelsTable(specs))
		fmt.Println()
		return nil
	},
}

func init() {
	RootCmd.AddCommand(modelsCmd)
	modelsCmd.Flags().StringVar(&modelsGroupFilter, "group", "", "Filter models by group name (e.g. 'all', '4', 'flash', 'lite', 'exp')")
}
