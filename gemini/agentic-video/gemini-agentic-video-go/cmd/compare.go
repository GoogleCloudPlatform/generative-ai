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

	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/models"
	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/runner"
	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/ui"
	"github.com/spf13/cobra"
	"google.golang.org/genai"
)

var (
	compareVideoURI   string
	comparePrompt     string
	compareThinking   string
	compareConcurrent bool
	compareModels     string
	compareStream     bool
)

// compareCmd represents the compare command.
var compareCmd = &cobra.Command{
	Use:     "compare",
	GroupID: groupBenchmarking,
	Short:   "Benchmark processing modes (Agentic vs. Static) or models (3.8-flash, Gemini 4 series, helium)",
	Long: `Executes side-by-side performance comparisons on the same video:

1. Mode Comparison (Default): Compares Agentic timeline navigation vs. Static 1 FPS
   frame ingestion on a single model (gemini-4-hydrogen by default).
2. Model Comparison (--models): Compares multiple model generations (e.g. 3.8-flash,
   4-hydrogen, 4-argon, 4-carbon, 4-neon, gemini-helium) running Agentic video
   understanding concurrently in parallel goroutines.`,
	Example: `  # Benchmark Agentic vs. Static 1-FPS concurrently on the default 54m earnings call
  gemini-agentic-video-go compare

  # Benchmark Agentic vs. Static on Gemini 4 Neon using a YouTube Short
  gemini-agentic-video-go compare --model gemini-4-neon --video "https://www.youtube.com/shorts/y-mrGw1wW8E"

  # Multi-model shootout across the Gemini 4 series (hydrogen, argon, carbon, neon)
  gemini-agentic-video-go compare --models 4 --video "https://www.youtube.com/shorts/y-mrGw1wW8E"

  # Multi-model shootout across all generations (3.8-flash + Gemini 4 series)
  gemini-agentic-video-go compare --models all --video "https://www.youtube.com/shorts/y-mrGw1wW8E"

  # Multi-model shootout comparing 4 Carbon vs. 4 Neon on GCS Trailcam
  gemini-agentic-video-go compare --models carbon,neon \
    --video "gs://generativeai-downloads/videos/Jukin_Trailcam_Videounderstanding.mp4" \
    --prompt "Create a timestamped log of every animal sighting."`,
	RunE: func(cmd *cobra.Command, args []string) error {
		thinking, err := runner.ParseThinkingLevelE(compareThinking)
		if err != nil {
			return err
		}

		ctx, cancel := withCommandTimeout(cmd.Context())
		defer cancel()

		genaiClient, err := InitClient(ctx)
		if err != nil {
			return err
		}

		// Multi-Model Benchmark branch
		modelsList := resolveModelsList(compareModels)
		if len(modelsList) > 1 {
			for _, mID := range modelsList {
				if err := runner.ValidateThinkingLevel(mID, thinking); err != nil {
					return err
				}
			}

			var tracker *ui.MultiModelTracker
			if !jsonFlag {
				tracker = ui.NewMultiModelTracker(modelsList)
				tracker.Start()
			}

			results := runner.ExecuteMultiModelBenchmark(ctx, genaiClient, modelsList, runner.Request{
				VideoURI:        compareVideoURI,
				Prompt:          comparePrompt,
				Mode:            genai.MediaProcessingAgentic,
				ThinkingLevel:   thinking,
				IncludeThoughts: compareStream,
				Stream:          compareStream,
				Logger:          debugLogger,
				OnProgress: func(progress runner.StreamProgress) {
					if tracker != nil {
						tracker.UpdateProgress(progress)
					}
				},
			}, func(mID string, done bool, result *runner.Result, err error) {
				if tracker != nil {
					tracker.Update(mID, done, result, err)
				}
			})
			if tracker != nil {
				tracker.Stop()
			}

			if jsonFlag {
				return writeJSON(results)
			}
			fmt.Println(ui.RenderMultiModelTable(results))
			return nil
		}

		targetModel := modelFlag
		if len(modelsList) == 1 {
			targetModel = modelsList[0]
		}
		if err := runner.ValidateThinkingLevel(targetModel, thinking); err != nil {
			return err
		}

		// Single Model: Concurrent Mode Benchmark (Agentic vs Static)
		if compareConcurrent {
			var tracker *ui.BenchmarkTracker
			if !jsonFlag {
				tracker = ui.NewBenchmarkTracker()
				tracker.Start()
			}

			benchResult := runner.ExecuteConcurrentBenchmark(ctx, genaiClient, runner.Request{
				ModelID:         targetModel,
				VideoURI:        compareVideoURI,
				Prompt:          comparePrompt,
				ThinkingLevel:   thinking,
				IncludeThoughts: compareStream,
				Stream:          compareStream,
				Logger:          debugLogger,
				OnProgress: func(progress runner.StreamProgress) {
					if tracker != nil {
						tracker.UpdateProgress(progress)
					}
				},
			}, func(agenticDone, staticDone bool, agenticResult, staticResult *runner.Result, aErr, sErr error) {
				if tracker != nil {
					tracker.Update(agenticDone, staticDone, agenticResult, staticResult, aErr, sErr)
				}
			})

			if tracker != nil {
				tracker.SetErrors(benchResult.AgenticError, benchResult.StaticError)
				tracker.Stop()
			}

			if benchResult.AgenticError != nil && benchResult.StaticError != nil {
				return fmt.Errorf("both benchmarks failed: agentic: %v; static: %v", benchResult.AgenticError, benchResult.StaticError)
			}
			if benchResult.AgenticError != nil {
				return fmt.Errorf("agentic benchmark failed: %w", benchResult.AgenticError)
			}
			if benchResult.StaticError != nil {
				return fmt.Errorf("static benchmark failed: %w", benchResult.StaticError)
			}

			if jsonFlag {
				return writeJSON(benchResult)
			}

			aUsage := benchResult.AgenticResult.Usage
			sUsage := benchResult.StaticResult.Usage
			fmt.Println(ui.RenderBenchmarkTable(aUsage, sUsage, benchResult.AgenticResult.Duration, benchResult.StaticResult.Duration))
			return nil
		}

		// Sequential fallback
		if !jsonFlag {
			fmt.Println(">>> Step 1/2: Executing with AGENTIC video processing...")
		}
		agenticResult, err := runner.Execute(ctx, genaiClient, runner.Request{
			ModelID:       targetModel,
			VideoURI:      compareVideoURI,
			Prompt:        comparePrompt,
			Mode:          genai.MediaProcessingAgentic,
			ThinkingLevel: thinking,
			Logger:        debugLogger,
		})
		if err != nil {
			return fmt.Errorf("agentic run failed: %w", err)
		}
		if !jsonFlag {
			fmt.Printf("    Agentic Run Complete (%v, %d tokens)\n\n",
				agenticResult.Duration.Round(time.Millisecond),
				totalTokens(agenticResult))
			fmt.Println(">>> Step 2/2: Executing with STATIC 1-FPS frame ingestion...")
		}

		staticResult, err := runner.Execute(ctx, genaiClient, runner.Request{
			ModelID:       targetModel,
			VideoURI:      compareVideoURI,
			Prompt:        comparePrompt,
			Mode:          genai.MediaProcessingStatic,
			ThinkingLevel: thinking,
			Logger:        debugLogger,
		})
		if err != nil {
			return fmt.Errorf("static run failed: %w", err)
		}
		if jsonFlag {
			return writeJSON(&runner.BenchmarkResult{
				AgenticResult: agenticResult,
				StaticResult:  staticResult,
			})
		}

		fmt.Printf("    Static Run Complete (%v, %d tokens)\n\n",
			staticResult.Duration.Round(time.Millisecond),
			totalTokens(staticResult))

		fmt.Println(ui.RenderBenchmarkTable(agenticResult.Usage, staticResult.Usage, agenticResult.Duration, staticResult.Duration))
		return nil
	},
}

func totalTokens(result *runner.Result) int32 {
	if result != nil && result.Usage != nil {
		return result.Usage.TotalTokenCount
	}
	return 0
}

func resolveModelsList(flagVal string) []string {
	return models.Resolve(flagVal)
}

func init() {
	RootCmd.AddCommand(compareCmd)

	compareCmd.Flags().StringVarP(&compareVideoURI, "video", "v", "https://www.youtube.com/watch?v=LzExSq9DU9w", "Video URI for comparison benchmark")
	compareCmd.Flags().StringVar(&comparePrompt, "prompt", "What were the key revenue figures mentioned by the presenter, and at what timestamp do they appear?", "Prompt for comparison benchmark")
	compareCmd.Flags().StringVar(&compareThinking, "thinking", "medium", "Thinking level: 'low', 'medium', or 'high'")
	compareCmd.Flags().BoolVar(&compareConcurrent, "concurrent", true, "Execute Agentic and Static benchmarks concurrently in parallel goroutines with live telemetry")
	compareCmd.Flags().StringVar(&compareModels, "models", "", "Compare across multiple models (e.g. 'all', '4', 'flash', or 'hydrogen,argon,carbon,neon')")
	compareCmd.Flags().BoolVar(&compareStream, "stream", true, "Stream benchmark responses for live thought/hop progress and connection keepalive")
}
