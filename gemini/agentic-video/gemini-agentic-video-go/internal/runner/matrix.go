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
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"google.golang.org/genai"
)

// MatrixScenario defines one benchmark scenario executed across all target models.
type MatrixScenario struct {
	ID            int                 `json:"id"`
	Name          string              `json:"name"`
	Title         string              `json:"title"`
	VideoURI      string              `json:"video_uri"`
	Prompt        string              `json:"prompt"`
	ThinkingLevel genai.ThinkingLevel `json:"thinking_level"`
}

// MatrixRequest configures a multi-scenario, multi-model benchmark matrix run.
type MatrixRequest struct {
	Models    []string
	Scenarios []MatrixScenario
	Runs      int
	Stream    bool
	Logger    *slog.Logger
}

// MatrixScenarioRun records the per-model results for one scenario execution.
type MatrixScenarioRun struct {
	Scenario MatrixScenario         `json:"scenario"`
	RunIndex int                    `json:"run_index"`
	Results  []ModelBenchmarkResult `json:"results"`
	Duration time.Duration          `json:"duration"`
}

// MatrixReport aggregates all scenario runs in a benchmark matrix execution.
type MatrixReport struct {
	Models          []string            `json:"models"`
	RunsPerScenario int                 `json:"runs_per_scenario"`
	Scenarios       []MatrixScenarioRun `json:"scenarios"`
	TotalWallClock  time.Duration       `json:"total_wall_clock"`
}

// MatrixCallbacks receives lifecycle events during a multi-scenario matrix execution.
type MatrixCallbacks struct {
	OnScenarioStart func(scenario MatrixScenario, runIndex, totalRuns int)
	OnModelProgress func(scenario MatrixScenario, runIndex int, progress StreamProgress)
	OnModelDone     func(scenario MatrixScenario, runIndex int, modelID string, res *Result, err error)
	OnScenarioDone  func(run MatrixScenarioRun)
}

// ValidateMatrixRequest validates model list, scenarios, runs count, and thinking compatibility upfront.
func ValidateMatrixRequest(req MatrixRequest) error {
	if len(req.Models) == 0 {
		return fmt.Errorf("at least one model is required for matrix execution\nHint: pass --models=all or --models=4")
	}
	if len(req.Scenarios) == 0 {
		return fmt.Errorf("at least one scenario is required for matrix execution\nHint: pass --scenarios=4,1,3")
	}
	runs := req.Runs
	if runs == 0 {
		runs = 1
	}
	if runs < 1 {
		return fmt.Errorf("runs must be >= 1, got %d", req.Runs)
	}
	for _, sc := range req.Scenarios {
		for _, mID := range req.Models {
			if err := ValidateThinkingLevel(mID, sc.ThinkingLevel); err != nil {
				return fmt.Errorf("scenario %d (%q): %w", sc.ID, sc.Name, err)
			}
		}
	}
	return nil
}

// ExecuteMatrix executes each scenario across all models concurrently (one scenario at a time,
// repeating req.Runs times per scenario) and returns the aggregated MatrixReport.
func ExecuteMatrix(ctx context.Context, client *genai.Client, req MatrixRequest, cb MatrixCallbacks) (MatrixReport, error) {
	if err := ValidateMatrixRequest(req); err != nil {
		return MatrixReport{}, err
	}
	runs := req.Runs
	if runs == 0 {
		runs = 1
	}

	start := time.Now()
	report := MatrixReport{
		Models:          slices.Clone(req.Models),
		RunsPerScenario: runs,
		Scenarios:       make([]MatrixScenarioRun, 0, len(req.Scenarios)*runs),
	}

	for _, sc := range req.Scenarios {
		for runIdx := 1; runIdx <= runs; runIdx++ {
			if cb.OnScenarioStart != nil {
				cb.OnScenarioStart(sc, runIdx, runs)
			}
			scStart := time.Now()
			results := ExecuteMultiModelBenchmark(ctx, client, req.Models, Request{
				VideoURI:        sc.VideoURI,
				Prompt:          sc.Prompt,
				Mode:            genai.MediaProcessingAgentic,
				ThinkingLevel:   sc.ThinkingLevel,
				IncludeThoughts: req.Stream,
				Stream:          req.Stream,
				Logger:          req.Logger,
				OnProgress: func(progress StreamProgress) {
					if cb.OnModelProgress != nil {
						cb.OnModelProgress(sc, runIdx, progress)
					}
				},
			}, func(modelID string, done bool, res *Result, err error) {
				if done && cb.OnModelDone != nil {
					cb.OnModelDone(sc, runIdx, modelID, res, err)
				}
			})

			scRun := MatrixScenarioRun{
				Scenario: sc,
				RunIndex: runIdx,
				Results:  results,
				Duration: time.Since(scStart),
			}
			report.Scenarios = append(report.Scenarios, scRun)
			if cb.OnScenarioDone != nil {
				cb.OnScenarioDone(scRun)
			}
		}
	}

	report.TotalWallClock = time.Since(start)
	return report, nil
}
