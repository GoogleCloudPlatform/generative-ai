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
	"time"

	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/telemetry"
	"google.golang.org/genai"
)

const (
	defaultProbeVideoURI = "https://www.youtube.com/shorts/y-mrGw1wW8E"
	defaultProbePrompt   = "Explain this video"
)

// ProbeRequest configures a capability probe against a single Gemini model.
type ProbeRequest struct {
	ModelID      string
	VideoURI     string
	Prompt       string
	IncludeTurns bool
	Logger       *slog.Logger
}

// ProbeCheck captures the outcome and telemetry of one capability check.
type ProbeCheck struct {
	Name     string                                      `json:"name"`
	Passed   bool                                        `json:"passed"`
	Duration time.Duration                               `json:"duration"`
	TTFB     time.Duration                               `json:"ttfb,omitempty"`
	ToolHops int                                         `json:"tool_hops"`
	Usage    *genai.GenerateContentResponseUsageMetadata `json:"usage,omitempty"`
	Detail   string                                      `json:"detail,omitempty"`
	Error    string                                      `json:"error,omitempty"`
}

// ProbeCapabilities summarizes the verified API capabilities of a probed model.
type ProbeCapabilities struct {
	AgenticVideo     bool `json:"agentic_video"`
	StaticVideo      bool `json:"static_video"`
	Streaming        bool `json:"streaming"`
	MinimalThinking  bool `json:"minimal_thinking"`
	ThoughtSummaries bool `json:"thought_summaries"`
	MultiTurnReuse   bool `json:"multi_turn_reuse"`
}

// ProbeReport aggregates all checks and discovered capabilities for a probed model.
type ProbeReport struct {
	ModelID        string            `json:"model_id"`
	VideoURI       string            `json:"video_uri"`
	Capabilities   ProbeCapabilities `json:"capabilities"`
	Checks         []ProbeCheck      `json:"checks"`
	TotalWallClock time.Duration     `json:"total_wall_clock"`
}

// ProbeCallback is invoked as each individual probe check completes.
type ProbeCallback func(check ProbeCheck)

// ExecuteProbe runs a compact capability check suite against req.ModelID to verify
// Agentic video, Static 1-FPS, SSE streaming, minimal thinking, thought summaries,
// and optional multi-turn ThoughtSignature reuse directly against the live API.
func ExecuteProbe(ctx context.Context, client *genai.Client, req ProbeRequest, onCheck ProbeCallback) ProbeReport {
	start := time.Now()
	videoURI := req.VideoURI
	if videoURI == "" {
		videoURI = defaultProbeVideoURI
	}
	prompt := req.Prompt
	if prompt == "" {
		prompt = defaultProbePrompt
	}

	report := ProbeReport{
		ModelID:  req.ModelID,
		VideoURI: NormalizeVideoURI(videoURI),
	}

	record := func(check ProbeCheck) {
		report.Checks = append(report.Checks, check)
		if onCheck != nil {
			onCheck(check)
		}
	}

	// 1. Agentic streaming + thoughts check
	agenticCheck, agenticRes := runSingleProbeCheck(ctx, client, "agentic_stream", Request{
		ModelID:                req.ModelID,
		VideoURI:               videoURI,
		Prompt:                 prompt,
		Mode:                   genai.MediaProcessingAgentic,
		ThinkingLevel:          genai.ThinkingLevelMedium,
		IncludeThoughts:        true,
		Stream:                 true,
		SkipThinkingValidation: true,
		Logger:                 req.Logger,
	})
	if agenticCheck.Passed && agenticRes != nil {
		report.Capabilities.AgenticVideo = true
		report.Capabilities.Streaming = true
		if len(agenticRes.Thoughts) > 0 {
			report.Capabilities.ThoughtSummaries = true
			agenticCheck.Detail = fmt.Sprintf("%d thought block(s), %d tool hop(s)", len(agenticRes.Thoughts), agenticRes.ToolHops)
		} else if agenticRes.Usage != nil && agenticRes.Usage.ThoughtsTokenCount > 0 {
			agenticCheck.Detail = fmt.Sprintf("no thought summaries emitted (%d reasoning tokens), %d tool hop(s)", agenticRes.Usage.ThoughtsTokenCount, agenticRes.ToolHops)
		} else {
			agenticCheck.Detail = fmt.Sprintf("%d tool hop(s)", agenticRes.ToolHops)
		}
	}
	record(agenticCheck)

	// 2. Static 1-FPS streaming check
	staticCheck, staticRes := runSingleProbeCheck(ctx, client, "static_stream", Request{
		ModelID:                req.ModelID,
		VideoURI:               videoURI,
		Prompt:                 prompt,
		Mode:                   genai.MediaProcessingStatic,
		ThinkingLevel:          genai.ThinkingLevelMedium,
		IncludeThoughts:        true,
		Stream:                 true,
		SkipThinkingValidation: true,
		Logger:                 req.Logger,
	})
	if staticCheck.Passed {
		report.Capabilities.StaticVideo = true
		if agenticRes != nil && agenticRes.Usage != nil && staticRes != nil && staticRes.Usage != nil {
			pct := telemetry.TokenReductionPct(int64(agenticRes.Usage.TotalTokenCount), int64(staticRes.Usage.TotalTokenCount))
			staticCheck.Detail = fmt.Sprintf("agentic saved %+.1f%% tokens vs static", pct)
		}
	}
	record(staticCheck)

	// 3. Minimal thinking support check (intentionally bypasses local client-side guard)
	minimalCheck, _ := runSingleProbeCheck(ctx, client, "thinking_minimal", Request{
		ModelID:                req.ModelID,
		VideoURI:               videoURI,
		Prompt:                 prompt,
		Mode:                   genai.MediaProcessingAgentic,
		ThinkingLevel:          genai.ThinkingLevelMinimal,
		IncludeThoughts:        false,
		Stream:                 false,
		SkipThinkingValidation: true,
		Logger:                 req.Logger,
	})
	if minimalCheck.Passed {
		report.Capabilities.MinimalThinking = true
		minimalCheck.Detail = "ThinkingLevelMinimal accepted by API"
	}
	record(minimalCheck)

	// 4. Optional multi-turn ThoughtSignature context reuse check
	if req.IncludeTurns {
		turnCheck, reused := runMultiTurnProbeCheck(ctx, client, req.ModelID, videoURI, req.Logger)
		report.Capabilities.MultiTurnReuse = reused
		record(turnCheck)
	}

	report.TotalWallClock = time.Since(start)
	return report
}

func runSingleProbeCheck(ctx context.Context, client *genai.Client, name string, req Request) (ProbeCheck, *Result) {
	checkStart := time.Now()
	var (
		res *Result
		err error
	)
	if req.Stream {
		res, err = ExecuteStream(ctx, client, req, nil)
	} else {
		res, err = Execute(ctx, client, req)
	}
	dur := time.Since(checkStart)
	if err != nil {
		return ProbeCheck{
			Name:     name,
			Passed:   false,
			Duration: dur,
			Error:    err.Error(),
		}, nil
	}
	check := ProbeCheck{
		Name:     name,
		Passed:   true,
		Duration: res.Duration,
		TTFB:     res.TTFB,
		ToolHops: res.ToolHops,
		Usage:    res.Usage,
	}
	return check, res
}

func runMultiTurnProbeCheck(ctx context.Context, client *genai.Client, modelID, videoURI string, logger *slog.Logger) (ProbeCheck, bool) {
	checkStart := time.Now()
	turns := []string{
		"What is the main topic of this video in one sentence?",
		"Which specific goal or outcome did the speaker emphasize?",
	}
	results, err := ExecuteMultiTurnRequest(ctx, client, MultiTurnRequest{
		ModelID:       modelID,
		VideoURI:      videoURI,
		Turns:         turns,
		ThinkingLevel: genai.ThinkingLevelMedium,
		Logger:        logger,
	}, nil)
	dur := time.Since(checkStart)
	if err != nil {
		return ProbeCheck{
			Name:     "multiturn_reuse",
			Passed:   false,
			Duration: dur,
			Error:    err.Error(),
		}, false
	}
	if len(results) < 2 || results[1] == nil {
		return ProbeCheck{
			Name:     "multiturn_reuse",
			Passed:   false,
			Duration: dur,
			Error:    "expected 2 turn results",
		}, false
	}
	turn2 := results[1]
	reused := turn2.Usage != nil && turn2.Usage.ToolUsePromptTokenCount == 0
	var turn2ToolTokens int32
	if turn2.Usage != nil {
		turn2ToolTokens = turn2.Usage.ToolUsePromptTokenCount
	}
	detail := fmt.Sprintf("turn 2 tool-use tokens: %d (hops: %d)", turn2ToolTokens, turn2.ToolHops)
	if reused {
		detail = fmt.Sprintf("context reused (turn 2 tool-use tokens: 0, %v)", turn2.Duration.Round(time.Millisecond))
	}
	return ProbeCheck{
		Name:     "multiturn_reuse",
		Passed:   reused,
		Duration: dur,
		ToolHops: turn2.ToolHops,
		Usage:    turn2.Usage,
		Detail:   detail,
	}, reused
}
