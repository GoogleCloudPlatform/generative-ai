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

package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/telemetry"
	"github.com/charmbracelet/lipgloss"
	"google.golang.org/genai"
)

// RenderBanner creates a styled application header card.
func RenderBanner(model, backend, project, location string) string {
	title := TitleStyle.Render(" ✦ GEMINI AGENTIC VIDEO ✦ ")
	sub := SubtitleStyle.Render("Go SDK Reference (google.golang.org/genai)")

	var lines []string
	lines = append(lines, title+" "+sub)
	lines = append(lines, MutedStyle.Render("Engine:   ")+BoldWhite.Render(model))
	lines = append(lines, MutedStyle.Render("Backend:  ")+CyanStyle.Render(strings.ToUpper(backend)))
	if backend != "gemini" && project != "" {
		lines = append(lines, MutedStyle.Render("Project:  ")+BoldWhite.Render(project)+"  "+MutedStyle.Render("Region: ")+CyanStyle.Render(location))
	}

	content := lipgloss.JoinVertical(lipgloss.Left, lines...)
	return HeaderBox.Render(content)
}

// RenderTelemetryCard formats token usage and latency into a structured card.
func RenderTelemetryCard(usage *genai.GenerateContentResponseUsageMetadata, mode genai.MediaProcessing, duration time.Duration) string {
	header := SubtitleStyle.Render("⚡ Execution Telemetry & Cost Breakdown")
	modeBadge := RenderModeBadge(mode)

	durStr := GreenStyle.Render(fmt.Sprintf("%v", duration.Round(time.Millisecond)))
	durLine := fmt.Sprintf("  • Duration:            %s", durStr)

	if usage == nil {
		content := lipgloss.JoinVertical(lipgloss.Left, header+" "+modeBadge, durLine)
		return CardBox.Render(content)
	}

	totalTok := BoldWhite.Render(fmt.Sprintf("%d", usage.TotalTokenCount))
	promptTokStr := fmt.Sprintf("%d (text prompt + URI metadata; 0 video frames)", usage.PromptTokenCount)
	if mode == genai.MediaProcessingStatic {
		promptDetails := telemetry.FormatModalityDetails(usage.PromptTokensDetails)
		if promptDetails != "" {
			promptTokStr = fmt.Sprintf("%d (%s; 100%% of video frames at 1 FPS)", usage.PromptTokenCount, promptDetails)
		} else {
			promptTokStr = fmt.Sprintf("%d (includes 100%% of video frames at 1 FPS)", usage.PromptTokenCount)
		}
	}
	promptTok := MutedStyle.Render(promptTokStr)

	candTok := BoldWhite.Render(fmt.Sprintf("%d", usage.CandidatesTokenCount))

	var lines []string
	lines = append(lines, header+" "+modeBadge)
	lines = append(lines, durLine)
	lines = append(lines, fmt.Sprintf("  • Total Consumed:      %s", totalTok))
	lines = append(lines, fmt.Sprintf("  • Prompt Tokens:       %s", promptTok))

	if usage.ToolUsePromptTokenCount > 0 {
		toolDetails := telemetry.FormatModalityDetails(usage.ToolUsePromptTokensDetails)
		toolTokStr := fmt.Sprintf("%d (dynamic load_video chunks)", usage.ToolUsePromptTokenCount)
		if toolDetails != "" {
			toolTokStr = fmt.Sprintf("%d (%s via load_video)", usage.ToolUsePromptTokenCount, toolDetails)
		}
		lines = append(lines, fmt.Sprintf("  • Tool-Use Tokens:     %s", CyanStyle.Render(toolTokStr)))
	}

	if usage.CachedContentTokenCount > 0 {
		cacheDetails := telemetry.FormatModalityDetails(usage.CacheTokensDetails)
		cacheTokStr := fmt.Sprintf("%d (implicit multi-hop context cache)", usage.CachedContentTokenCount)
		if cacheDetails != "" {
			cacheTokStr = fmt.Sprintf("%d (%s cached across hops)", usage.CachedContentTokenCount, cacheDetails)
		}
		lines = append(lines, fmt.Sprintf("  • Cached Tokens:       %s", PassStyle.Render(cacheTokStr)))
	}

	lines = append(lines, fmt.Sprintf("  • Candidate Output:    %s", candTok))

	if usage.ThoughtsTokenCount > 0 {
		thoughtTokStr := fmt.Sprintf("%d (Think ➔ Act planning & synthesis)", usage.ThoughtsTokenCount)
		if mode == genai.MediaProcessingStatic {
			thoughtTokStr = fmt.Sprintf("%d", usage.ThoughtsTokenCount)
		}
		lines = append(lines, fmt.Sprintf("  • Reasoning Thoughts:  %s", IDStyle.Render(thoughtTokStr)))
	}

	content := lipgloss.JoinVertical(lipgloss.Left, lines...)
	return CardBox.Render(content)
}

// RenderThoughtsCard formats intermediate Think -> Act reasoning hops into the X-Ray inspector card.
func RenderThoughtsCard(thoughts []string, hops int) string {
	return RenderThoughtsCardWithUsage(thoughts, hops, 0)
}

// RenderThoughtsCardWithUsage formats intermediate Think -> Act reasoning hops into the X-Ray
// inspector card, surfacing reasoning token counts when a model omits text thought summaries.
func RenderThoughtsCardWithUsage(thoughts []string, hops int, thoughtTokens int32) string {
	if len(thoughts) == 0 && hops == 0 && thoughtTokens == 0 {
		return ""
	}
	header := SubtitleStyle.Render("🔬 Agentic X-Ray: Think ➔ Act Timeline Navigation Trace")
	hopBadge := BadgeAgentic.Render(fmt.Sprintf("%d TOOL HOPS", hops))

	var lines []string
	lines = append(lines, header+" "+hopBadge)
	if len(thoughts) == 0 {
		if thoughtTokens > 0 {
			lines = append(lines, MutedStyle.Render(fmt.Sprintf("  (Model spent %d reasoning tokens but did not emit intermediate thought summaries)", thoughtTokens)))
		} else {
			lines = append(lines, MutedStyle.Render("  (No intermediate thought summaries returned by model)"))
		}
	} else {
		for i, t := range thoughts {
			stepLabel := IDStyle.Render(fmt.Sprintf("  [Hop %d]", i+1))
			trimmed := strings.TrimSpace(t)
			lines = append(lines, fmt.Sprintf("%s %s", stepLabel, MutedStyle.Render(trimmed)))
		}
	}

	content := lipgloss.JoinVertical(lipgloss.Left, lines...)
	return CardBox.Render(content)
}
