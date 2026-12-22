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
	"strconv"
	"strings"
	"time"

	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/catalog"
	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/models"
	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/runner"
	"github.com/GoogleCloudPlatform/generative-ai/gemini/agentic-video/gemini-agentic-video-go/internal/telemetry"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"
	"google.golang.org/genai"
)

// RenderCatalogTable formats the preset scenarios into a styled Lipgloss table.
func RenderCatalogTable(scenarios []catalog.Scenario) string {
	headerStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(ColorWhite).
		Background(ColorGeminiBlue).
		Align(lipgloss.Center).
		Padding(0, 1)

	baseCellStyle := lipgloss.NewStyle().Padding(0, 1)
	zebraStyle := baseCellStyle.Background(ColorZebraBg)

	tbl := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(ColorGeminiBlue)).
		Headers("ID", "Mode", "Identifier", "Title & Capabilities").
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == table.HeaderRow {
				return headerStyle
			}
			style := baseCellStyle
			if row%2 == 0 {
				style = zebraStyle
			}
			switch col {
			case 0:
				return style.Bold(true).Foreground(ColorWhite).Align(lipgloss.Center)
			case 2:
				return style.Foreground(ColorGeminiCyan).Bold(true)
			default:
				return style.Foreground(ColorWhite)
			}
		})

	for _, sc := range scenarios {
		isMultiVideo := len(sc.MultiVideos) > 0
		isMultiTurn := len(sc.MultiTurns) > 0
		typeBadge := RenderScenarioTypeBadge(sc.Mode, isMultiVideo, isMultiTurn)

		tbl.Row(
			strconv.Itoa(sc.ID),
			typeBadge,
			sc.Name,
			sc.Title,
		)
	}

	header := SectionHeader.Render("📋 Built-In Tutorial Scenarios (Run with: ./bin/gemini-agentic-video-go example <id>)")
	return lipgloss.JoinVertical(lipgloss.Left, header, tbl.Render())
}

// RenderBenchmarkTable renders the side-by-side Agentic vs Static benchmark comparison.
func RenderBenchmarkTable(agenticUsage, staticUsage *genai.GenerateContentResponseUsageMetadata, agenticDuration, staticDuration time.Duration) string {
	var agenticTotal, staticTotal int64
	var (
		agenticPrompt, staticPrompt         int32
		agenticCandidates, staticCandidates int32
		agenticToolUse, staticToolUse       int32
		agenticCached, staticCached         int32
		agenticThoughts, staticThoughts     int32
		agenticToolDetails                  string
	)

	if agenticUsage != nil {
		agenticTotal = int64(agenticUsage.TotalTokenCount)
		agenticPrompt = agenticUsage.PromptTokenCount
		agenticToolUse = agenticUsage.ToolUsePromptTokenCount
		agenticCached = agenticUsage.CachedContentTokenCount
		agenticCandidates = agenticUsage.CandidatesTokenCount
		agenticThoughts = agenticUsage.ThoughtsTokenCount
		agenticToolDetails = telemetry.FormatModalityDetails(agenticUsage.ToolUsePromptTokensDetails)
	}
	if staticUsage != nil {
		staticTotal = int64(staticUsage.TotalTokenCount)
		staticPrompt = staticUsage.PromptTokenCount
		staticToolUse = staticUsage.ToolUsePromptTokenCount
		staticCached = staticUsage.CachedContentTokenCount
		staticCandidates = staticUsage.CandidatesTokenCount
		staticThoughts = staticUsage.ThoughtsTokenCount
	}

	tokenDeltaPct := telemetry.TokenReductionPct(agenticTotal, staticTotal)

	headerStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(ColorWhite).
		Background(ColorGeminiBlue).
		Align(lipgloss.Center).
		Padding(0, 1)

	baseCellStyle := lipgloss.NewStyle().Padding(0, 1)
	zebraStyle := baseCellStyle.Background(ColorZebraBg)

	tbl := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(ColorGeminiBlue)).
		Headers("Performance Metric", "Agentic Video", "Static (1 FPS)", "Delta / Observation").
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == table.HeaderRow {
				return headerStyle
			}
			style := baseCellStyle
			if row%2 == 0 {
				style = zebraStyle
			}
			switch col {
			case 0:
				return style.Bold(true).Foreground(ColorWhite)
			case 1:
				return style.Foreground(ColorGeminiCyan).Align(lipgloss.Right)
			case 2:
				return style.Foreground(ColorWarning).Align(lipgloss.Right)
			case 3:
				if row == 0 {
					return style.Foreground(ColorSuccess).Bold(true)
				}
				return style.Foreground(ColorWhite)
			default:
				return style
			}
		})

	totalDeltaStr := fmt.Sprintf("%+.1f%% net spend", tokenDeltaPct)
	if tokenDeltaPct > 0 {
		totalDeltaStr = fmt.Sprintf("🟢 %+.1f%% reduction", tokenDeltaPct)
	}

	promptDeltaStr := fmt.Sprintf("%+d input tokens", agenticPrompt-staticPrompt)
	candDeltaStr := fmt.Sprintf("%+d output tokens", agenticCandidates-staticCandidates)
	latDeltaStr := fmt.Sprintf("%v diff", (agenticDuration - staticDuration).Round(time.Millisecond))

	agenticToolStr := fmt.Sprintf("%d (dynamic frames)", agenticToolUse)
	if agenticToolDetails != "" {
		agenticToolStr = fmt.Sprintf("%d (%s)", agenticToolUse, agenticToolDetails)
	}

	tbl.Row(
		"Total Consumed Tokens",
		fmt.Sprintf("%d", agenticTotal),
		fmt.Sprintf("%d", staticTotal),
		totalDeltaStr,
	)
	tbl.Row(
		"Prompt Tokens (Input)",
		fmt.Sprintf("%d (text only)", agenticPrompt),
		fmt.Sprintf("%d (all frames)", staticPrompt),
		promptDeltaStr,
	)
	tbl.Row(
		"Tool-Use Tokens (load_video)",
		agenticToolStr,
		fmt.Sprintf("%d", staticToolUse),
		"targeted chunk loading",
	)
	if agenticCached > 0 || staticCached > 0 {
		tbl.Row(
			"Cached Tokens (Implicit)",
			fmt.Sprintf("%d", agenticCached),
			fmt.Sprintf("%d", staticCached),
			"multi-hop context reuse",
		)
	}
	tbl.Row(
		"Candidate Tokens (Output)",
		fmt.Sprintf("%d", agenticCandidates),
		fmt.Sprintf("%d", staticCandidates),
		candDeltaStr,
	)
	tbl.Row(
		"Reasoning Thoughts Tokens",
		fmt.Sprintf("%d (planning)", agenticThoughts),
		fmt.Sprintf("%d", staticThoughts),
		"Think ➔ Act navigation",
	)
	tbl.Row(
		"Latency (Wall Clock)",
		fmt.Sprintf("%v", agenticDuration.Round(time.Millisecond)),
		fmt.Sprintf("%v", staticDuration.Round(time.Millisecond)),
		latDeltaStr,
	)

	title := SectionHeader.Render("⚡ PERFORMANCE BENCHMARK: AGENTIC VIDEO vs. STATIC (1 FPS) INGESTION")
	footer := MutedStyle.Render("💡 Insight: In Agentic mode, prompt tokens contain 0 video frames upfront. Targeted video/transcript chunks\n   are fetched on-demand via load_video (Tool-Use Tokens) guided by Think ➔ Act reasoning.")

	return lipgloss.JoinVertical(lipgloss.Left, title, tbl.Render(), footer)
}

// RenderMultiModelTable renders a performance matrix comparing multiple Gemini models on the same video.
func RenderMultiModelTable(results []runner.ModelBenchmarkResult) string {
	if len(results) == 0 {
		return ""
	}

	headerStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(ColorWhite).
		Background(ColorGeminiBlue).
		Align(lipgloss.Center).
		Padding(0, 1)

	baseCellStyle := lipgloss.NewStyle().Padding(0, 1)
	zebraStyle := baseCellStyle.Background(ColorZebraBg)

	headers := []string{"Performance Metric"}
	for _, res := range results {
		headers = append(headers, res.ModelID)
	}

	tbl := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(ColorGeminiBlue)).
		Headers(headers...).
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == table.HeaderRow {
				return headerStyle
			}
			style := baseCellStyle
			if row%2 == 0 {
				style = zebraStyle
			}
			if col == 0 {
				return style.Bold(true).Foreground(ColorWhite)
			}
			return style.Align(lipgloss.Right)
		})

	// Row 1: Status
	statusRow := []string{"Execution Status"}
	for _, r := range results {
		if r.Error != nil {
			statusRow = append(statusRow, "❌ Failed")
		} else {
			statusRow = append(statusRow, "✅ Completed")
		}
	}
	tbl.Row(statusRow...)

	// Row 2: Latency
	latencyRow := []string{"Latency (Wall Clock)"}
	for _, r := range results {
		if r.Error != nil {
			latencyRow = append(latencyRow, "—")
		} else {
			latencyRow = append(latencyRow, fmt.Sprintf("%v", r.Duration.Round(time.Millisecond)))
		}
	}
	tbl.Row(latencyRow...)

	// Row 3: Total Tokens
	totalTokRow := []string{"Total Consumed Tokens"}
	for _, r := range results {
		if r.Result != nil && r.Result.Usage != nil {
			totalTokRow = append(totalTokRow, fmt.Sprintf("%d", r.Result.Usage.TotalTokenCount))
		} else {
			totalTokRow = append(totalTokRow, "—")
		}
	}
	tbl.Row(totalTokRow...)

	// Row 4: Prompt Tokens
	promptTokRow := []string{"Prompt Tokens (Input)"}
	for _, r := range results {
		if r.Result != nil && r.Result.Usage != nil {
			promptTokRow = append(promptTokRow, fmt.Sprintf("%d (text only)", r.Result.Usage.PromptTokenCount))
		} else {
			promptTokRow = append(promptTokRow, "—")
		}
	}
	tbl.Row(promptTokRow...)

	// Row 5: Tool-Use Tokens
	toolTokRow := []string{"Tool-Use Tokens (load_video)"}
	hasCached := false
	for _, r := range results {
		if r.Result != nil && r.Result.Usage != nil {
			if r.Result.Usage.CachedContentTokenCount > 0 {
				hasCached = true
			}
			details := telemetry.FormatModalityDetails(r.Result.Usage.ToolUsePromptTokensDetails)
			if details != "" {
				toolTokRow = append(toolTokRow, fmt.Sprintf("%d (%s)", r.Result.Usage.ToolUsePromptTokenCount, details))
			} else {
				toolTokRow = append(toolTokRow, fmt.Sprintf("%d", r.Result.Usage.ToolUsePromptTokenCount))
			}
		} else {
			toolTokRow = append(toolTokRow, "—")
		}
	}
	tbl.Row(toolTokRow...)

	// Optional Row: Cached Tokens
	if hasCached {
		cacheTokRow := []string{"Cached Tokens (Implicit)"}
		for _, r := range results {
			if r.Result != nil && r.Result.Usage != nil {
				cacheTokRow = append(cacheTokRow, fmt.Sprintf("%d", r.Result.Usage.CachedContentTokenCount))
			} else {
				cacheTokRow = append(cacheTokRow, "—")
			}
		}
		tbl.Row(cacheTokRow...)
	}

	// Row 6: Candidate Tokens
	candTokRow := []string{"Candidate Output Tokens"}
	for _, r := range results {
		if r.Result != nil && r.Result.Usage != nil {
			candTokRow = append(candTokRow, fmt.Sprintf("%d", r.Result.Usage.CandidatesTokenCount))
		} else {
			candTokRow = append(candTokRow, "—")
		}
	}
	tbl.Row(candTokRow...)

	// Row 7: Reasoning Thoughts
	thoughtTokRow := []string{"Reasoning Thoughts Tokens"}
	for _, r := range results {
		if r.Result != nil && r.Result.Usage != nil {
			thoughtTokRow = append(thoughtTokRow, fmt.Sprintf("%d (planning)", r.Result.Usage.ThoughtsTokenCount))
		} else {
			thoughtTokRow = append(thoughtTokRow, "—")
		}
	}
	tbl.Row(thoughtTokRow...)

	// Row 8: Tool Hops
	hopsRow := []string{"Timeline Hops (load_video)"}
	for _, r := range results {
		if r.Result != nil {
			hopsRow = append(hopsRow, fmt.Sprintf("%d", r.Result.ToolHops))
		} else {
			hopsRow = append(hopsRow, "—")
		}
	}
	tbl.Row(hopsRow...)

	title := SectionHeader.Render("🏎️  MULTI-MODEL BENCHMARK MATRIX (Agentic Video Understanding)")
	footer := MutedStyle.Render("💡 Cross-Model Analysis: Compare wall-clock latency, tool-use token budgets, implicit cache reuse,\n   and timeline hops across models running the identical Agentic Video query in parallel.")

	return lipgloss.JoinVertical(lipgloss.Left, title, tbl.Render(), footer)
}

// RenderModelsTable renders the central model registry as a styled Lipgloss table.
func RenderModelsTable(specs []models.Spec) string {
	if len(specs) == 0 {
		return MutedStyle.Render("No models matched the selected filter.")
	}

	headerStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(ColorWhite).
		Background(ColorGeminiBlue).
		Align(lipgloss.Center).
		Padding(0, 1)

	baseCellStyle := lipgloss.NewStyle().Padding(0, 1)
	zebraStyle := baseCellStyle.Background(ColorZebraBg)

	tbl := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(ColorGeminiBlue)).
		Headers("Model ID", "Aliases", "Groups", "Minimal", "Role & Capabilities").
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == table.HeaderRow {
				return headerStyle
			}
			style := baseCellStyle
			if row%2 == 0 {
				style = zebraStyle
			}
			switch col {
			case 0:
				return style.Foreground(ColorGeminiCyan).Bold(true)
			case 3:
				return style.Align(lipgloss.Center).Foreground(ColorWhite)
			default:
				return style.Foreground(ColorWhite)
			}
		})

	for _, spec := range specs {
		idLabel := fmt.Sprintf("%s %s", spec.Icon, spec.ID)
		if spec.ID == models.DefaultID {
			idLabel += " (default)"
		}
		minimalCell := "—"
		if spec.SupportsMinimalThinking {
			minimalCell = "✅"
		}
		tbl.Row(
			idLabel,
			strings.Join(spec.Aliases, ", "),
			strings.Join(spec.Groups, ", "),
			minimalCell,
			spec.Summary,
		)
	}

	header := SectionHeader.Render("🧭 Registered Gemini Models (Any ad-hoc model ID is also accepted via --model)")
	return lipgloss.JoinVertical(lipgloss.Left, header, tbl.Render())
}

// RenderProbeReport formats a model capability probe report into a Lipgloss table and summary card.
func RenderProbeReport(report runner.ProbeReport) string {
	headerStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(ColorWhite).
		Background(ColorGeminiBlue).
		Align(lipgloss.Center).
		Padding(0, 1)

	baseCellStyle := lipgloss.NewStyle().Padding(0, 1)
	zebraStyle := baseCellStyle.Background(ColorZebraBg)

	tbl := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(ColorGeminiBlue)).
		Headers("Capability Check", "Status", "Wall-Clock", "TTFB", "Tokens", "Details / Error").
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == table.HeaderRow {
				return headerStyle
			}
			style := baseCellStyle
			if row%2 == 0 {
				style = zebraStyle
			}
			switch col {
			case 0:
				return style.Bold(true).Foreground(ColorWhite)
			case 1:
				return style.Align(lipgloss.Center)
			case 2, 3, 4:
				return style.Align(lipgloss.Right).Foreground(ColorGeminiCyan)
			default:
				return style.Foreground(ColorWhite)
			}
		})

	for _, check := range report.Checks {
		status := "❌ Fail"
		if check.Passed {
			status = "✅ Pass"
		}
		ttfbStr := "—"
		if check.TTFB > 0 {
			ttfbStr = check.TTFB.Round(time.Millisecond).String()
		}
		tokStr := "—"
		if check.Usage != nil {
			tokStr = formatCommaInt(int64(check.Usage.TotalTokenCount))
		}
		detail := check.Detail
		if check.Error != "" {
			detail = check.Error
		}
		tbl.Row(
			check.Name,
			status,
			check.Duration.Round(time.Millisecond).String(),
			ttfbStr,
			tokStr,
			detail,
		)
	}

	caps := report.Capabilities
	boolMark := func(ok bool) string {
		if ok {
			return GreenStyle.Render("yes")
		}
		return WarnStyle.Render("no")
	}
	multiTurnChecked := false
	for _, check := range report.Checks {
		if check.Name == "multiturn_reuse" {
			multiTurnChecked = true
			break
		}
	}
	multiTurnMark := MutedStyle.Render("skipped")
	if multiTurnChecked {
		multiTurnMark = boolMark(caps.MultiTurnReuse)
	}

	summary := CardBox.Render(lipgloss.JoinVertical(lipgloss.Left,
		SubtitleStyle.Render(fmt.Sprintf("🔎 Capability Profile: %s (Total: %v)", report.ModelID, report.TotalWallClock.Round(time.Millisecond))),
		fmt.Sprintf("  • Agentic Video: %s   • Static 1-FPS: %s   • Streaming: %s",
			boolMark(caps.AgenticVideo), boolMark(caps.StaticVideo), boolMark(caps.Streaming)),
		fmt.Sprintf("  • Minimal Thinking: %s   • Thought Summaries: %s   • Multi-Turn Reuse: %s",
			boolMark(caps.MinimalThinking), boolMark(caps.ThoughtSummaries), multiTurnMark),
	))

	title := SectionHeader.Render(fmt.Sprintf("🧪 MODEL CAPABILITY PROBE: %s", report.ModelID))
	return lipgloss.JoinVertical(lipgloss.Left, title, tbl.Render(), summary)
}

// RenderMatrixMarkdown renders a multi-scenario MatrixReport as a GitHub-flavored Markdown table
// suitable for pasting directly into documentation or benchmark logs.
func RenderMatrixMarkdown(report runner.MatrixReport) string {
	var b strings.Builder
	b.WriteString("| Scenario | Model | Mode | Wall-Clock | Total Tokens | Prompt | Tool-Use (`load_video`) | Thoughts | Output |\n")
	b.WriteString("| :--- | :--- | :--- | ---: | ---: | ---: | :--- | ---: | ---: |\n")

	for _, run := range report.Scenarios {
		scLabel := fmt.Sprintf("**Scenario %d: %s**", run.Scenario.ID, run.Scenario.Name)
		if report.RunsPerScenario > 1 {
			scLabel = fmt.Sprintf("**Scenario %d: %s** (run %d/%d)", run.Scenario.ID, run.Scenario.Name, run.RunIndex, report.RunsPerScenario)
		}
		modeLabel := fmt.Sprintf("Agentic (`%s`)", string(run.Scenario.ThinkingLevel))
		for _, res := range run.Results {
			if res.Error != nil || res.Result == nil || res.Result.Usage == nil {
				errMsg := "failed"
				if res.Error != nil {
					errMsg = strings.ReplaceAll(res.Error.Error(), "|", "/")
				}
				fmt.Fprintf(&b, "| %s | `%s` | %s | — | — | — | ❌ %s | — | — |\n", scLabel, res.ModelID, modeLabel, errMsg)
				continue
			}
			u := res.Result.Usage
			toolSummary := formatToolUseMarkdown(u, res.Result.ToolHops)
			fmt.Fprintf(&b, "| %s | `%s` | %s | `%s` | `%s` | `%s` | %s | `%s` | `%s` |\n",
				scLabel,
				res.ModelID,
				modeLabel,
				formatDurationCompact(res.Duration),
				formatCommaInt(int64(u.TotalTokenCount)),
				formatCommaInt(int64(u.PromptTokenCount)),
				toolSummary,
				formatCommaInt(int64(u.ThoughtsTokenCount)),
				formatCommaInt(int64(u.CandidatesTokenCount)),
			)
		}
	}
	return b.String()
}

func formatToolUseMarkdown(usage *genai.GenerateContentResponseUsageMetadata, hops int) string {
	if usage == nil {
		return "—"
	}
	var annotations []string
	if len(usage.ToolUsePromptTokensDetails) > 0 {
		var modParts []string
		for _, d := range usage.ToolUsePromptTokensDetails {
			if d == nil || d.TokenCount <= 0 {
				continue
			}
			modParts = append(modParts, fmt.Sprintf("%s: %s", string(d.Modality), formatCompactTokens(int64(d.TokenCount))))
		}
		if len(modParts) > 0 {
			annotations = append(annotations, strings.Join(modParts, ", "))
		}
	}
	if hops > 0 {
		unit := "hops"
		if hops == 1 {
			unit = "hop"
		}
		annotations = append(annotations, fmt.Sprintf("%d %s", hops, unit))
	}
	if usage.CachedContentTokenCount > 0 {
		annotations = append(annotations, fmt.Sprintf("`%s` cached", formatCompactTokens(int64(usage.CachedContentTokenCount))))
	}
	base := fmt.Sprintf("`%s`", formatCommaInt(int64(usage.ToolUsePromptTokenCount)))
	if len(annotations) == 0 {
		return base
	}
	return fmt.Sprintf("%s (%s)", base, strings.Join(annotations, ", "))
}

func formatDurationCompact(d time.Duration) string {
	sec := d.Seconds()
	if sec >= 60 {
		mins := int(sec) / 60
		rem := sec - float64(mins*60)
		return fmt.Sprintf("%dm %04.1fs", mins, rem)
	}
	return fmt.Sprintf("%.1fs", sec)
}

func formatCompactTokens(n int64) string {
	if n >= 1000 {
		return fmt.Sprintf("%.1fK", float64(n)/1000.0)
	}
	return strconv.FormatInt(n, 10)
}

func formatCommaInt(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	raw := strconv.FormatInt(n, 10)
	if len(raw) <= 3 {
		if neg {
			return "-" + raw
		}
		return raw
	}
	var parts []string
	for len(raw) > 3 {
		parts = append(parts, raw[len(raw)-3:])
		raw = raw[:len(raw)-3]
	}
	parts = append(parts, raw)
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	joined := strings.Join(parts, ",")
	if neg {
		return "-" + joined
	}
	return joined
}
