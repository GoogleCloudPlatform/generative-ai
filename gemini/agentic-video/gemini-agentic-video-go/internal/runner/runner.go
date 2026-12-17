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

// Package runner executes single-video, multi-video, streaming, and multi-turn requests.
package runner

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"google.golang.org/genai"
)

// Request defines the parameters for a single-video query.
type Request struct {
	ModelID         string
	VideoURI        string
	MIMEType        string
	Prompt          string
	Mode            genai.MediaProcessing
	ThinkingLevel   genai.ThinkingLevel
	IncludeThoughts bool
	Stream          bool
	OnProgress      ProgressCallback
	Logger          *slog.Logger
}

// StreamProgress captures mid-flight streaming activity for live progress displays and logging.
type StreamProgress struct {
	ModelID       string
	Mode          genai.MediaProcessing
	Phase         string
	ToolHops      int
	ThoughtChars  int
	TextChars     int
	LatestThought string
}

// ProgressCallback receives mid-flight streaming activity updates during execution.
type ProgressCallback func(progress StreamProgress)

// VideoInput represents a video in a multi-video request.
type VideoInput struct {
	URI      string
	MIMEType string
	Mode     genai.MediaProcessing
}

// MultiVideoRequest defines parameters for analyzing multiple videos in one prompt.
type MultiVideoRequest struct {
	ModelID         string
	Videos          []VideoInput
	Prompt          string
	ThinkingLevel   genai.ThinkingLevel
	IncludeThoughts bool
}

// Result captures the model output, reasoning trace, and performance telemetry.
type Result struct {
	Title    string
	Mode     genai.MediaProcessing
	Text     string
	Thoughts []string
	ToolHops int
	Duration time.Duration
	Usage    *genai.GenerateContentResponseUsageMetadata
}

// StreamCallback receives real-time text or thought chunks during streaming generation.
type StreamCallback func(chunkText string, isThought bool)

// MultiTurnCallback receives progress updates as each conversational turn completes.
type MultiTurnCallback func(turnNum, totalTurns int, prompt string, res *Result)

// BenchmarkResult encapsulates outputs from concurrent Agentic vs. Static execution.
type BenchmarkResult struct {
	AgenticResult  *Result
	AgenticError   error
	StaticResult   *Result
	StaticError    error
	TotalWallClock time.Duration
}

// BenchmarkProgressCallback receives updates when individual benchmark pipelines complete.
type BenchmarkProgressCallback func(agenticDone, staticDone bool, aRes, sRes *Result, aErr, sErr error)

// ModelBenchmarkResult captures the execution output for a specific model.
type ModelBenchmarkResult struct {
	ModelID  string
	Result   *Result
	Error    error
	Duration time.Duration
}

// ModelProgressCallback receives updates when an individual model run finishes.
type ModelProgressCallback func(modelID string, done bool, res *Result, err error)

// NormalizeVideoURI converts public Google Cloud Storage HTTPS URLs into native gs:// URIs
// so the server-side load_video tool accesses GCS directly rather than hitting web-fetch size limits.
func NormalizeVideoURI(uri string) string {
	trimmed := strings.TrimSpace(uri)
	for _, prefix := range []string{
		"https://storage.googleapis.com/",
		"http://storage.googleapis.com/",
		"https://storage.cloud.google.com/",
		"http://storage.cloud.google.com/",
	} {
		if strings.HasPrefix(trimmed, prefix) {
			rest := strings.TrimPrefix(trimmed, prefix)
			if rest != "" {
				return "gs://" + rest
			}
		}
	}
	return trimmed
}

// Execute performs a single-video understanding request.
func Execute(ctx context.Context, client *genai.Client, req Request) (*Result, error) {
	if err := ValidateThinkingLevel(req.ModelID, req.ThinkingLevel); err != nil {
		return nil, err
	}

	mimeType := req.MIMEType
	if mimeType == "" {
		mimeType = "video/mp4"
	}

	// 1. Create the video part with selected processing mode
	videoPart := genai.NewPartFromURI(NormalizeVideoURI(req.VideoURI), mimeType)
	videoPart.MediaProcessing = req.Mode

	// 2. Wrap parts (best practice: text prompt follows video object)
	contents := []*genai.Content{
		genai.NewContentFromParts([]*genai.Part{
			videoPart,
			genai.NewPartFromText(req.Prompt),
		}, genai.RoleUser),
	}

	// 3. Configure generation with reasoning thinking level
	genConfig := &genai.GenerateContentConfig{
		ThinkingConfig: &genai.ThinkingConfig{
			ThinkingLevel:   req.ThinkingLevel,
			IncludeThoughts: req.IncludeThoughts,
		},
	}

	if req.Logger != nil {
		req.Logger.Debug("execute start",
			"model", req.ModelID,
			"mode", string(req.Mode),
			"thinking", string(req.ThinkingLevel),
			"include_thoughts", req.IncludeThoughts,
			"video_uri", NormalizeVideoURI(req.VideoURI),
		)
	}

	start := time.Now()
	response, err := client.Models.GenerateContent(ctx, req.ModelID, contents, genConfig)
	duration := time.Since(start)
	if err != nil {
		if req.Logger != nil {
			req.Logger.Error("execute error",
				"model", req.ModelID,
				"mode", string(req.Mode),
				"duration", duration.Round(time.Millisecond).String(),
				"err", err,
			)
		}
		return nil, fmt.Errorf("generating content: %w", err)
	}

	thoughts, hops := extractResponseDetails(response)
	if req.Logger != nil {
		var totalTokens int32
		if response.UsageMetadata != nil {
			totalTokens = response.UsageMetadata.TotalTokenCount
		}
		req.Logger.Debug("execute complete",
			"model", req.ModelID,
			"mode", string(req.Mode),
			"duration", duration.Round(time.Millisecond).String(),
			"tool_hops", hops,
			"total_tokens", totalTokens,
		)
	}

	return &Result{
		Mode:     req.Mode,
		Text:     response.Text(),
		Thoughts: thoughts,
		ToolHops: hops,
		Duration: duration,
		Usage:    response.UsageMetadata,
	}, nil
}

// ExecuteStream performs a streaming single-video understanding request with automatic continuation.
func ExecuteStream(ctx context.Context, client *genai.Client, req Request, onChunk StreamCallback) (*Result, error) {
	if err := ValidateThinkingLevel(req.ModelID, req.ThinkingLevel); err != nil {
		return nil, err
	}

	mimeType := req.MIMEType
	if mimeType == "" {
		mimeType = "video/mp4"
	}

	videoPart := genai.NewPartFromURI(NormalizeVideoURI(req.VideoURI), mimeType)
	videoPart.MediaProcessing = req.Mode

	contents := []*genai.Content{
		genai.NewContentFromParts([]*genai.Part{
			videoPart,
			genai.NewPartFromText(req.Prompt),
		}, genai.RoleUser),
	}

	genConfig := &genai.GenerateContentConfig{
		ThinkingConfig: &genai.ThinkingConfig{
			ThinkingLevel:   req.ThinkingLevel,
			IncludeThoughts: req.IncludeThoughts,
		},
	}

	if req.Logger != nil {
		req.Logger.Debug("stream start",
			"model", req.ModelID,
			"mode", string(req.Mode),
			"thinking", string(req.ThinkingLevel),
			"include_thoughts", req.IncludeThoughts,
			"video_uri", NormalizeVideoURI(req.VideoURI),
		)
	}
	if req.OnProgress != nil {
		req.OnProgress(StreamProgress{
			ModelID: req.ModelID,
			Mode:    req.Mode,
			Phase:   "connecting",
		})
	}

	start := time.Now()
	var textBuilder strings.Builder
	var thoughtBuilder strings.Builder
	var thoughts []string
	var sigOnlyParts int
	var thoughtChars int
	var textChars int
	var firstChunkSeen bool
	var answerStarted bool
	var lastHeadline string
	var lastLoggedHops int
	var lastUsage *genai.GenerateContentResponseUsageMetadata

	emitProgress := func(phase string) {
		if req.OnProgress == nil {
			return
		}
		req.OnProgress(StreamProgress{
			ModelID:       req.ModelID,
			Mode:          req.Mode,
			Phase:         phase,
			ToolHops:      (sigOnlyParts + 1) / 2,
			ThoughtChars:  thoughtChars,
			TextChars:     textChars,
			LatestThought: lastHeadline,
		})
	}

	flushThought := func() {
		if trimmed := strings.TrimSpace(thoughtBuilder.String()); trimmed != "" {
			thoughts = append(thoughts, trimmed)
			thoughtBuilder.Reset()
		}
	}

	for chunk, err := range client.Models.GenerateContentStream(ctx, req.ModelID, contents, genConfig) {
		if err != nil {
			if req.Logger != nil {
				req.Logger.Error("stream error",
					"model", req.ModelID,
					"mode", string(req.Mode),
					"duration", time.Since(start).Round(time.Millisecond).String(),
					"tool_hops", (sigOnlyParts+1)/2,
					"err", err,
				)
			}
			return nil, fmt.Errorf("streaming content: %w", err)
		}
		if chunk == nil {
			continue
		}
		if !firstChunkSeen {
			firstChunkSeen = true
			if req.Logger != nil {
				req.Logger.Debug("stream first chunk",
					"model", req.ModelID,
					"mode", string(req.Mode),
					"ttfb", time.Since(start).Round(time.Millisecond).String(),
				)
			}
		}
		if chunk.UsageMetadata != nil {
			lastUsage = chunk.UsageMetadata
		}
		for _, cand := range chunk.Candidates {
			if cand == nil || cand.Content == nil {
				continue
			}
			for _, part := range cand.Content.Parts {
				if part == nil {
					continue
				}
				if part.Thought {
					if part.Text != "" {
						thoughtBuilder.WriteString(part.Text)
						thoughtChars += len(part.Text)
						if headline := extractThoughtHeadline(thoughtBuilder.String()); headline != "" && headline != lastHeadline {
							lastHeadline = headline
							if req.Logger != nil {
								req.Logger.Debug("stream thought",
									"model", req.ModelID,
									"mode", string(req.Mode),
									"elapsed", time.Since(start).Round(time.Millisecond).String(),
									"headline", headline,
								)
							}
						}
						emitProgress("thinking")
						if onChunk != nil {
							onChunk(part.Text, true)
						}
					}
					continue
				}
				if part.Text != "" {
					flushThought()
					textBuilder.WriteString(part.Text)
					textChars += len(part.Text)
					if !answerStarted {
						answerStarted = true
						if req.Logger != nil {
							req.Logger.Debug("stream answer start",
								"model", req.ModelID,
								"mode", string(req.Mode),
								"elapsed", time.Since(start).Round(time.Millisecond).String(),
								"tool_hops", (sigOnlyParts+1)/2,
							)
						}
					}
					emitProgress("streaming")
					if onChunk != nil {
						onChunk(part.Text, false)
					}
				} else if len(part.ThoughtSignature) > 0 {
					flushThought()
					sigOnlyParts++
					hops := (sigOnlyParts + 1) / 2
					if req.Logger != nil && hops > lastLoggedHops {
						lastLoggedHops = hops
						req.Logger.Debug("stream tool hop",
							"model", req.ModelID,
							"mode", string(req.Mode),
							"elapsed", time.Since(start).Round(time.Millisecond).String(),
							"tool_hops", hops,
						)
					}
					emitProgress("loading_video")
				}
			}
		}
	}
	flushThought()
	duration := time.Since(start)
	hops := (sigOnlyParts + 1) / 2

	if req.Logger != nil {
		var totalTokens int32
		if lastUsage != nil {
			totalTokens = lastUsage.TotalTokenCount
		}
		req.Logger.Debug("stream complete",
			"model", req.ModelID,
			"mode", string(req.Mode),
			"duration", duration.Round(time.Millisecond).String(),
			"tool_hops", hops,
			"thought_chars", thoughtChars,
			"text_chars", textChars,
			"total_tokens", totalTokens,
		)
	}

	return &Result{
		Mode:     req.Mode,
		Text:     textBuilder.String(),
		Thoughts: thoughts,
		ToolHops: hops,
		Duration: duration,
		Usage:    lastUsage,
	}, nil
}

// ExecuteMultiVideo performs comparative synthesis across multiple videos in a single prompt.
func ExecuteMultiVideo(ctx context.Context, client *genai.Client, req MultiVideoRequest) (*Result, error) {
	if err := ValidateThinkingLevel(req.ModelID, req.ThinkingLevel); err != nil {
		return nil, err
	}

	var parts []*genai.Part
	allStatic := len(req.Videos) > 0

	for _, video := range req.Videos {
		mimeType := video.MIMEType
		if mimeType == "" {
			mimeType = "video/mp4"
		}
		if video.Mode != genai.MediaProcessingStatic {
			allStatic = false
		}
		part := genai.NewPartFromURI(NormalizeVideoURI(video.URI), mimeType)
		part.MediaProcessing = video.Mode
		parts = append(parts, part)
	}

	// Text prompt placed after all video parts
	parts = append(parts, genai.NewPartFromText(req.Prompt))

	contents := []*genai.Content{
		genai.NewContentFromParts(parts, genai.RoleUser),
	}

	genConfig := &genai.GenerateContentConfig{
		ThinkingConfig: &genai.ThinkingConfig{
			ThinkingLevel:   req.ThinkingLevel,
			IncludeThoughts: req.IncludeThoughts,
		},
	}

	start := time.Now()
	response, err := client.Models.GenerateContent(ctx, req.ModelID, contents, genConfig)
	duration := time.Since(start)
	if err != nil {
		return nil, fmt.Errorf("generating multi-video content: %w", err)
	}

	resMode := genai.MediaProcessingAgentic
	if allStatic {
		resMode = genai.MediaProcessingStatic
	}
	thoughts, hops := extractResponseDetails(response)

	return &Result{
		Mode:     resMode,
		Text:     response.Text(),
		Thoughts: thoughts,
		ToolHops: hops,
		Duration: duration,
		Usage:    response.UsageMetadata,
	}, nil
}

// ExecuteMultiTurn performs a multi-turn conversation preserving video context across turns.
func ExecuteMultiTurn(ctx context.Context, client *genai.Client, modelID, videoURI string, turns []string, thinking genai.ThinkingLevel) ([]*Result, error) {
	return ExecuteMultiTurnWithCallback(ctx, client, modelID, videoURI, turns, thinking, nil)
}

// ExecuteMultiTurnWithCallback performs a multi-turn conversation preserving navigated ThoughtSignatures
// across turns and invoking an optional callback after each turn.
func ExecuteMultiTurnWithCallback(
	ctx context.Context,
	client *genai.Client,
	modelID, videoURI string,
	turns []string,
	thinking genai.ThinkingLevel,
	callback MultiTurnCallback,
) ([]*Result, error) {
	if len(turns) == 0 {
		return nil, fmt.Errorf("at least one turn is required")
	}
	if err := ValidateThinkingLevel(modelID, thinking); err != nil {
		return nil, err
	}

	genConfig := &genai.GenerateContentConfig{
		ThinkingConfig: &genai.ThinkingConfig{
			ThinkingLevel: thinking,
		},
	}

	normalizedURI := NormalizeVideoURI(videoURI)
	var results []*Result
	var conversationHistory []*genai.Content

	for i, prompt := range turns {
		turnNum := i + 1

		var userContent *genai.Content
		if i == 0 {
			// First turn includes video part + initial prompt
			videoPart := genai.NewPartFromURI(normalizedURI, "video/mp4")
			videoPart.MediaProcessing = genai.MediaProcessingAgentic
			userContent = genai.NewContentFromParts([]*genai.Part{
				videoPart,
				genai.NewPartFromText(prompt),
			}, genai.RoleUser)
		} else {
			// Subsequent turns append user prompt to conversation history
			userContent = genai.NewContentFromText(prompt, genai.RoleUser)
		}
		conversationHistory = append(conversationHistory, userContent)

		start := time.Now()
		response, err := client.Models.GenerateContent(ctx, modelID, conversationHistory, genConfig)
		duration := time.Since(start)
		if err != nil {
			return results, fmt.Errorf("turn %d failed: %w", turnNum, err)
		}

		thoughts, hops := extractResponseDetails(response)
		result := &Result{
			Title:    fmt.Sprintf("Turn %d", turnNum),
			Mode:     genai.MediaProcessingAgentic,
			Text:     response.Text(),
			Thoughts: thoughts,
			ToolHops: hops,
			Duration: duration,
			Usage:    response.UsageMetadata,
		}
		results = append(results, result)

		// Preserve model text parts with their ThoughtSignature so follow-up turns
		// retain navigated timeline state without re-invoking load_video.
		conversationHistory = append(conversationHistory, ExtractModelTurnContent(response))

		if callback != nil {
			callback(turnNum, len(turns), prompt, result)
		}
	}

	return results, nil
}

// ExtractModelTurnContent extracts the non-thought text parts from a model response,
// preserving their ThoughtSignature so multi-turn conversations retain navigated video state
// while filtering out empty-text intermediate tool signature parts.
func ExtractModelTurnContent(resp *genai.GenerateContentResponse) *genai.Content {
	if resp != nil && len(resp.Candidates) > 0 && resp.Candidates[0] != nil && resp.Candidates[0].Content != nil {
		var validParts []*genai.Part
		for _, p := range resp.Candidates[0].Content.Parts {
			if p != nil && p.Text != "" && !p.Thought {
				validParts = append(validParts, p)
			}
		}
		if len(validParts) > 0 {
			return genai.NewContentFromParts(validParts, genai.RoleModel)
		}
	}
	var fallbackText string
	if resp != nil {
		fallbackText = resp.Text()
	}
	return genai.NewContentFromText(fallbackText, genai.RoleModel)
}

func extractResponseDetails(resp *genai.GenerateContentResponse) (thoughts []string, toolHops int) {
	if resp == nil || len(resp.Candidates) == 0 || resp.Candidates[0] == nil || resp.Candidates[0].Content == nil {
		return nil, 0
	}
	sigOnlyParts := 0
	for _, p := range resp.Candidates[0].Content.Parts {
		if p == nil {
			continue
		}
		if p.Thought && p.Text != "" {
			thoughts = append(thoughts, strings.TrimSpace(p.Text))
		} else if !p.Thought && p.Text == "" && len(p.ThoughtSignature) > 0 {
			sigOnlyParts++
		}
	}
	// Each internal load_video tool hop emits a call signature part and a result signature part.
	toolHops = (sigOnlyParts + 1) / 2
	return thoughts, toolHops
}

// ExecuteConcurrentBenchmark executes Agentic and Static video queries in parallel goroutines.
func ExecuteConcurrentBenchmark(
	ctx context.Context,
	client *genai.Client,
	req Request,
	callback BenchmarkProgressCallback,
) BenchmarkResult {
	start := time.Now()
	var res BenchmarkResult
	var mu sync.Mutex
	var wg sync.WaitGroup

	agenticReq := req
	agenticReq.Mode = genai.MediaProcessingAgentic

	staticReq := req
	staticReq.Mode = genai.MediaProcessingStatic

	wg.Add(2)

	// Goroutine 1: Agentic Processing
	go func() {
		defer wg.Done()
		agenticResult, agenticErr := executeBenchmarkRequest(ctx, client, agenticReq)
		mu.Lock()
		res.AgenticResult = agenticResult
		res.AgenticError = agenticErr
		if callback != nil {
			callback(true, res.StaticResult != nil || res.StaticError != nil, agenticResult, res.StaticResult, agenticErr, res.StaticError)
		}
		mu.Unlock()
	}()

	// Goroutine 2: Static 1-FPS Processing
	go func() {
		defer wg.Done()
		staticResult, staticErr := executeBenchmarkRequest(ctx, client, staticReq)
		mu.Lock()
		res.StaticResult = staticResult
		res.StaticError = staticErr
		if callback != nil {
			callback(res.AgenticResult != nil || res.AgenticError != nil, true, res.AgenticResult, staticResult, res.AgenticError, staticErr)
		}
		mu.Unlock()
	}()

	wg.Wait()
	res.TotalWallClock = time.Since(start)
	return res
}

// ExecuteMultiModelBenchmark runs identical queries across multiple models in parallel goroutines.
func ExecuteMultiModelBenchmark(
	ctx context.Context,
	client *genai.Client,
	modelIDs []string,
	req Request,
	callback ModelProgressCallback,
) []ModelBenchmarkResult {
	results := make([]ModelBenchmarkResult, len(modelIDs))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for i, modelID := range modelIDs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			modelReq := req
			modelReq.ModelID = modelID
			mStart := time.Now()
			result, err := executeBenchmarkRequest(ctx, client, modelReq)
			mDur := time.Since(mStart)

			mu.Lock()
			results[i] = ModelBenchmarkResult{
				ModelID:  modelID,
				Result:   result,
				Error:    err,
				Duration: mDur,
			}
			if callback != nil {
				callback(modelID, true, result, err)
			}
			mu.Unlock()
		}()
	}

	wg.Wait()
	return results
}

func executeBenchmarkRequest(ctx context.Context, client *genai.Client, req Request) (*Result, error) {
	if req.Stream || req.OnProgress != nil {
		return ExecuteStream(ctx, client, req, nil)
	}
	return Execute(ctx, client, req)
}

// extractThoughtHeadline extracts the latest markdown bold heading (e.g. "**Scanning transcript**")
// or falls back to the first concise non-empty line of a reasoning block.
func extractThoughtHeadline(text string) string {
	const maxLen = 56
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}

	// Prefer the latest **Heading** marker emitted by Gemini thought summaries.
	var latestHeading string
	search := trimmed
	for {
		_, after, ok := strings.Cut(search, "**")
		if !ok {
			break
		}
		heading, rest, ok := strings.Cut(after, "**")
		if !ok {
			break
		}
		if h := strings.TrimSpace(heading); h != "" && !strings.Contains(h, "\n") {
			latestHeading = h
		}
		search = rest
	}
	if latestHeading != "" {
		return truncateRunes(latestHeading, maxLen)
	}

	// Fall back to the first non-empty line.
	for _, line := range strings.Split(trimmed, "\n") {
		if l := strings.TrimSpace(line); l != "" {
			return truncateRunes(l, maxLen)
		}
	}
	return ""
}

func truncateRunes(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	if maxLen <= 1 {
		return string(runes[:maxLen])
	}
	return string(runes[:maxLen-1]) + "…"
}

// ParseThinkingLevel maps string representation to genai.ThinkingLevel.
func ParseThinkingLevel(level string) genai.ThinkingLevel {
	parsed, _ := ParseThinkingLevelE(level)
	return parsed
}

// ParseThinkingLevelE maps string representation to genai.ThinkingLevel and returns an error for unknown values.
func ParseThinkingLevelE(level string) (genai.ThinkingLevel, error) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "low":
		return genai.ThinkingLevelLow, nil
	case "medium", "":
		return genai.ThinkingLevelMedium, nil
	case "high":
		return genai.ThinkingLevelHigh, nil
	case "minimal":
		return genai.ThinkingLevelMinimal, nil
	default:
		return genai.ThinkingLevelMedium, fmt.Errorf("unsupported thinking level %q\nHint: use --thinking=low, --thinking=medium, or --thinking=high", level)
	}
}

// ValidateThinkingLevel checks whether the selected thinking level is supported by the target model.
func ValidateThinkingLevel(modelID string, level genai.ThinkingLevel) error {
	if level != genai.ThinkingLevelMinimal {
		return nil
	}
	m := strings.ToLower(strings.TrimSpace(modelID))
	for _, unsupported := range []string{"3.8", "4-argon", "argon", "4-carbon", "carbon", "4-neon", "neon"} {
		if strings.Contains(m, unsupported) {
			return fmt.Errorf("thinking level %q is not supported by model %q\nHint: use --thinking=low, --thinking=medium, or --thinking=high", level, modelID)
		}
	}
	return nil
}

// ParseProcessingMode maps string representation to genai.MediaProcessing.
func ParseProcessingMode(mode string) genai.MediaProcessing {
	m, _ := ParseProcessingModeE(mode)
	return m
}

// ParseProcessingModeE maps string representation to genai.MediaProcessing and returns an error for unknown values.
func ParseProcessingModeE(mode string) (genai.MediaProcessing, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "agentic", "":
		return genai.MediaProcessingAgentic, nil
	case "static":
		return genai.MediaProcessingStatic, nil
	default:
		return genai.MediaProcessingAgentic, fmt.Errorf("unsupported processing mode %q\nHint: use --mode=agentic or --mode=static", mode)
	}
}
