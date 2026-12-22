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
	"time"

	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/runner"
	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/ui"
	"github.com/spf13/cobra"
)

var (
	probeVideoURI string
	probePrompt   string
	probeQuick    bool
)

// probeCmd represents the probe command.
var probeCmd = &cobra.Command{
	Use:     "probe",
	GroupID: groupBenchmarking,
	Short:   "Probe a model's live Agentic Video capabilities and limits",
	Long: `Runs a compact live capability check suite against any Gemini model ID
(registered or newly released) to verify Agentic video navigation, Static 1-FPS
processing, SSE streaming, minimal thinking acceptance, thought summary output,
and multi-turn ThoughtSignature context reuse.`,
	Example: `  # Probe the default model (gemini-4-hydrogen)
  gemini-agentic-video-go probe

  # Probe a newly released or ad-hoc model ID
  gemini-agentic-video-go probe --model gemini-4-neon

  # Run a fast probe skipping the 2-turn context-reuse check
  gemini-agentic-video-go probe --model gemini-4-argon --quick

  # Emit structured JSON capability report with HTTP debug logs
  gemini-agentic-video-go probe --model gemini-4-hydrogen --json --log-file probe.log`,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := withCommandTimeout(cmd.Context())
		defer cancel()

		genaiClient, err := InitClient(ctx)
		if err != nil {
			return err
		}

		var onCheck runner.ProbeCallback
		if !jsonFlag {
			fmt.Printf("Running capability probe for %s...\n\n", ui.CyanStyle.Render(modelFlag))
			onCheck = func(check runner.ProbeCheck) {
				mark := "❌"
				if check.Passed {
					mark = "✅"
				}
				info := check.Detail
				if check.Error != "" {
					info = check.Error
				}
				fmt.Printf("  %s %-18s %7s  %s\n", mark, check.Name, check.Duration.Round(time.Millisecond), info)
			}
		}

		report := runner.ExecuteProbe(ctx, genaiClient, runner.ProbeRequest{
			ModelID:      modelFlag,
			VideoURI:     probeVideoURI,
			Prompt:       probePrompt,
			IncludeTurns: !probeQuick,
			Logger:       debugLogger,
		}, onCheck)

		if jsonFlag {
			return writeJSON(report)
		}
		fmt.Println()
		fmt.Println(ui.RenderProbeReport(report))
		return nil
	},
}

func init() {
	RootCmd.AddCommand(probeCmd)
	probeCmd.Flags().StringVarP(&probeVideoURI, "video", "v", "https://www.youtube.com/shorts/y-mrGw1wW8E", "Short video URI used for capability probing")
	probeCmd.Flags().StringVar(&probePrompt, "prompt", "Explain this video", "Prompt used for single-turn probe checks")
	probeCmd.Flags().BoolVar(&probeQuick, "quick", false, "Skip the 2-turn ThoughtSignature context-reuse check for a faster probe")
}
