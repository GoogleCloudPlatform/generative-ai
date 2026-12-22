// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package catalog maintains a registry of demonstration scenarios for Agentic Video.
package catalog

import (
	"fmt"
	"strconv"
	"strings"

	"google.golang.org/genai"
)

// Scenario describes a preset demonstration scenario.
type Scenario struct {
	ID            int
	Name          string
	Title         string
	Description   string
	VideoURI      string
	Prompt        string
	Mode          genai.MediaProcessing
	ThinkingLevel genai.ThinkingLevel
	MultiTurns    []string
	MultiVideos   []string
}

// Scenarios is the master registry of built-in agentic video scenarios.
var Scenarios = []Scenario{
	{
		ID:            1,
		Name:          "youtube-agentic",
		Title:         "Agentic Video Understanding (YouTube Long-form)",
		Description:   "Dynamic timeline navigation & transcript triage on an Alphabet earnings call.",
		VideoURI:      "https://www.youtube.com/watch?v=LzExSq9DU9w",
		Prompt:        "What were the key revenue figures mentioned by the presenter, and at what timestamp do they appear?",
		Mode:          genai.MediaProcessingAgentic,
		ThinkingLevel: genai.ThinkingLevelMedium,
	},
	{
		ID:            2,
		Name:          "youtube-static",
		Title:         "Static Video Processing Comparison (YouTube Long-form)",
		Description:   "Runs the exact same query with static 1 FPS ingestion for direct latency/token benchmarking.",
		VideoURI:      "https://www.youtube.com/watch?v=LzExSq9DU9w",
		Prompt:        "What were the key revenue figures mentioned by the presenter, and at what timestamp do they appear?",
		Mode:          genai.MediaProcessingStatic,
		ThinkingLevel: genai.ThinkingLevelMedium,
	},
	{
		ID:            3,
		Name:          "trailcam",
		Title:         "Detailed Timestamp-Based Descriptions (GCS Video)",
		Description:   "High-thinking visual analysis on a wildlife trail-cam video stored in Google Cloud Storage.",
		VideoURI:      "gs://generativeai-downloads/videos/Jukin_Trailcam_Videounderstanding.mp4",
		Prompt:        "Describe what happens in this video in detail, with timestamps.",
		Mode:          genai.MediaProcessingAgentic,
		ThinkingLevel: genai.ThinkingLevelHigh,
	},
	{
		ID:            4,
		Name:          "shorts",
		Title:         "YouTube Shorts Video Understanding",
		Description:   "Rapid visual and audio explanation of short-form vertical cricket video.",
		VideoURI:      "https://www.youtube.com/shorts/y-mrGw1wW8E",
		Prompt:        "Explain this video",
		Mode:          genai.MediaProcessingAgentic,
		ThinkingLevel: genai.ThinkingLevelHigh,
	},
	{
		ID:            5,
		Name:          "multivideo",
		Title:         "Multi-Video Comparative Synthesis",
		Description:   "Demonstrates cross-video comparative analysis in a single prompt without blowing token context.",
		Prompt:        "Compare the visual setting, pacing, and subject matter between these two videos.",
		ThinkingLevel: genai.ThinkingLevelMedium,
		MultiVideos: []string{
			"https://www.youtube.com/shorts/y-mrGw1wW8E",
			"gs://generativeai-downloads/videos/Jukin_Trailcam_Videounderstanding.mp4",
		},
	},
	{
		ID:            6,
		Name:          "multiturn",
		Title:         "Multi-Turn Video Dialogue with Context Preservation",
		Description:   "Preserves navigated video context across follow-up conversational turns without re-uploading.",
		VideoURI:      "https://www.youtube.com/watch?v=LzExSq9DU9w",
		ThinkingLevel: genai.ThinkingLevelMedium,
		MultiTurns: []string{
			"What were the key revenue figures mentioned in the first 5 minutes?",
			"Who was the speaker during those remarks and what role do they hold?",
			"Did they mention anything about AI or Gemini during that timeframe?",
		},
	},
}

// Find returns a scenario matching the given numeric ID.
func Find(scenarioID int) (*Scenario, error) {
	for _, scenario := range Scenarios {
		if scenario.ID == scenarioID {
			return &scenario, nil
		}
	}
	return nil, fmt.Errorf("scenario %d not found (available: 1-%d)", scenarioID, len(Scenarios))
}

// FindByNameOrID looks up a scenario by numeric ID or short slug name (case-insensitive).
func FindByNameOrID(token string) (*Scenario, error) {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return nil, fmt.Errorf("scenario identifier cannot be empty")
	}
	if id, err := strconv.Atoi(trimmed); err == nil {
		return Find(id)
	}
	for _, scenario := range Scenarios {
		if strings.EqualFold(scenario.Name, trimmed) {
			copyScenario := scenario
			return &copyScenario, nil
		}
	}
	return nil, fmt.Errorf("scenario %q not found\nHint: run 'gemini-agentic-video-go example list' to view valid IDs and names", trimmed)
}

// BenchmarkSuite returns the canonical 3-scenario multi-model benchmark matrix in execution order:
// Scenario 4 (YouTube Short, MEDIUM), Scenario 1 (54m Earnings Call, MEDIUM), and Scenario 3 (GCS Trailcam, HIGH).
func BenchmarkSuite() []Scenario {
	suite := make([]Scenario, 0, 3)
	for _, entry := range []struct {
		id       int
		thinking genai.ThinkingLevel
	}{
		{id: 4, thinking: genai.ThinkingLevelMedium},
		{id: 1, thinking: genai.ThinkingLevelMedium},
		{id: 3, thinking: genai.ThinkingLevelHigh},
	} {
		if sc, err := Find(entry.id); err == nil {
			sc.Mode = genai.MediaProcessingAgentic
			sc.ThinkingLevel = entry.thinking
			suite = append(suite, *sc)
		}
	}
	return suite
}

// ResolveBenchmarks expands a comma-separated list of scenario IDs or names (e.g. "4,1,3" or "shorts,trailcam")
// for multi-model matrix execution. Empty, "default", or "all" returns BenchmarkSuite.
func ResolveBenchmarks(expr string) ([]Scenario, error) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" || strings.EqualFold(trimmed, "default") || strings.EqualFold(trimmed, "all") {
		return BenchmarkSuite(), nil
	}

	defaultByID := make(map[int]Scenario)
	for _, sc := range BenchmarkSuite() {
		defaultByID[sc.ID] = sc
	}

	var resolved []Scenario
	seen := make(map[int]bool)
	for _, rawToken := range strings.Split(trimmed, ",") {
		token := strings.TrimSpace(rawToken)
		if token == "" {
			continue
		}
		sc, err := FindByNameOrID(token)
		if err != nil {
			return nil, err
		}
		if len(sc.MultiVideos) > 0 || len(sc.MultiTurns) > 0 {
			return nil, fmt.Errorf("scenario %d (%q) is not a single-video matrix scenario\nHint: choose from single-video scenarios 1 (youtube-agentic), 3 (trailcam), or 4 (shorts)", sc.ID, sc.Name)
		}
		if seen[sc.ID] {
			continue
		}
		seen[sc.ID] = true
		if benchDefault, ok := defaultByID[sc.ID]; ok {
			resolved = append(resolved, benchDefault)
		} else {
			sc.Mode = genai.MediaProcessingAgentic
			resolved = append(resolved, *sc)
		}
	}
	if len(resolved) == 0 {
		return nil, fmt.Errorf("no valid benchmark scenarios selected from %q", expr)
	}
	return resolved, nil
}
