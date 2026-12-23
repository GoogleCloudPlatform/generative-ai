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
	"sync"

	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/catalog"
	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/models"
	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/runner"
	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/ui"
	"github.com/spf13/cobra"
)

var (
	matrixModels    string
	matrixScenarios string
	matrixRuns      int
	matrixStream    bool
	matrixMarkdown  bool
)

// matrixCmd represents the matrix command.
var matrixCmd = &cobra.Command{
	Use:     "matrix",
	GroupID: groupBenchmarking,
	Short:   "Run the multi-scenario, multi-model Agentic Video benchmark matrix",
	Long: `Executes the built-in Agentic Video benchmark suite (by default: Scenario 4
YouTube Short, Scenario 1 54m Earnings Call, and Scenario 3 GCS Trailcam)
across a set of models concurrently per scenario, emitting live progress,
summary tables, Markdown tables (--markdown), or structured JSON (--json).`,
	Example: `  # Run the full 3-scenario matrix across 3.8-flash, the Gemini 4 series, and gemini-helium
  gemini-agentic-video-go matrix --models all

  # Run a fast smoke matrix on Scenario 4 across the Gemini 4 series
  gemini-agentic-video-go matrix --models 4 --scenarios 4

  # Include an ad-hoc model ID and emit a ready-to-paste Markdown table
  gemini-agentic-video-go matrix --models all,gemini-4-neon --markdown

  # Run 2 passes per scenario and save structured JSON + HTTP debug logs
  gemini-agentic-video-go matrix --models flash --scenarios 4,1 --runs 2 --json --log-file matrix.log`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if jsonFlag && matrixMarkdown {
			return fmt.Errorf("--json and --markdown cannot be combined\nHint: choose either --json for structured data or --markdown for a Markdown table")
		}

		modelsList := models.Resolve(matrixModels)
		catalogScenarios, err := catalog.ResolveBenchmarks(matrixScenarios)
		if err != nil {
			return err
		}

		matrixSpecs := make([]runner.MatrixScenario, len(catalogScenarios))
		for i, sc := range catalogScenarios {
			matrixSpecs[i] = runner.MatrixScenario{
				ID:            sc.ID,
				Name:          sc.Name,
				Title:         sc.Title,
				VideoURI:      sc.VideoURI,
				Prompt:        sc.Prompt,
				ThinkingLevel: sc.ThinkingLevel,
			}
		}

		req := runner.MatrixRequest{
			Models:    modelsList,
			Scenarios: matrixSpecs,
			Runs:      matrixRuns,
			Stream:    matrixStream,
			Logger:    debugLogger,
		}
		if err := runner.ValidateMatrixRequest(req); err != nil {
			return err
		}

		ctx, cancel := withCommandTimeout(cmd.Context())
		defer cancel()

		genaiClient, err := initClient(ctx, jsonFlag || matrixMarkdown)
		if err != nil {
			return err
		}

		var (
			mu      sync.Mutex
			tracker *ui.MultiModelTracker
		)

		showInteractive := !jsonFlag && !matrixMarkdown
		callbacks := runner.MatrixCallbacks{
			OnScenarioStart: func(sc runner.MatrixScenario, runIndex, totalRuns int) {
				if !showInteractive {
					return
				}
				runSuffix := ""
				if totalRuns > 1 {
					runSuffix = fmt.Sprintf(" [Run %d/%d]", runIndex, totalRuns)
				}
				fmt.Printf("\n%s\n", ui.SectionHeader.Render(fmt.Sprintf("▶ Scenario %d (%s) — %s%s", sc.ID, sc.Name, string(sc.ThinkingLevel), runSuffix)))
				t := ui.NewMultiModelTracker(modelsList)
				mu.Lock()
				tracker = t
				mu.Unlock()
				t.Start()
			},
			OnModelProgress: func(_ runner.MatrixScenario, _ int, progress runner.StreamProgress) {
				mu.Lock()
				t := tracker
				mu.Unlock()
				if t != nil {
					t.UpdateProgress(progress)
				}
			},
			OnModelDone: func(_ runner.MatrixScenario, _ int, modelID string, res *runner.Result, err error) {
				mu.Lock()
				t := tracker
				mu.Unlock()
				if t != nil {
					t.Update(modelID, true, res, err)
				}
			},
			OnScenarioDone: func(scRun runner.MatrixScenarioRun) {
				mu.Lock()
				t := tracker
				tracker = nil
				mu.Unlock()
				if t != nil {
					t.Stop()
				}
				if showInteractive {
					fmt.Println(ui.RenderMultiModelTable(scRun.Results))
				}
			},
		}

		report, err := runner.ExecuteMatrix(ctx, genaiClient, req, callbacks)
		if err != nil {
			return err
		}

		if jsonFlag {
			return writeJSON(report)
		}
		if matrixMarkdown {
			fmt.Print(ui.RenderMatrixMarkdown(report))
			return nil
		}
		fmt.Printf("\n%s\n%s", ui.SectionHeader.Render("📋 Markdown Summary"), ui.RenderMatrixMarkdown(report))
		return nil
	},
}

func init() {
	RootCmd.AddCommand(matrixCmd)
	matrixCmd.Flags().StringVar(&matrixModels, "models", "all", "Models or group aliases to benchmark (e.g. 'all', '4', 'flash', or comma-separated IDs)")
	matrixCmd.Flags().StringVar(&matrixScenarios, "scenarios", "default", "Comma-separated benchmark scenario IDs or names (default: '4,1,3' i.e. shorts, youtube-agentic, trailcam)")
	matrixCmd.Flags().IntVar(&matrixRuns, "runs", 1, "Number of runs per scenario (use >1 to observe agentic hop variance)")
	matrixCmd.Flags().BoolVar(&matrixStream, "stream", true, "Stream benchmark responses for live thought/hop progress and connection keepalive")
	matrixCmd.Flags().BoolVar(&matrixMarkdown, "markdown", false, "Emit only a clean GitHub-flavored Markdown results table to stdout")
}
