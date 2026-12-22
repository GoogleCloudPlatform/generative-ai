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

// Package models provides the central registry of supported Gemini models,
// aliases, group shortcuts, and capability metadata.
package models

import (
	"slices"
	"strings"
)

// DefaultID is the default Gemini model used across CLI commands.
const DefaultID = "gemini-4-hydrogen"

// DefaultIcon is the fallback badge icon for unregistered or ad-hoc model IDs.
const DefaultIcon = "🔷"

// Tier classifies a registered model's release track.
type Tier string

const (
	// TierStable denotes generally supported baseline models.
	TierStable Tier = "stable"
	// TierExperimental denotes preview or experimental models excluded from the default stable baseline.
	TierExperimental Tier = "experimental"
)

// Spec describes a registered Gemini model and its CLI/runtime metadata.
type Spec struct {
	ID                      string   `json:"id"`
	Aliases                 []string `json:"aliases"`
	Groups                  []string `json:"groups"`
	Tier                    Tier     `json:"tier"`
	SupportsMinimalThinking bool     `json:"supports_minimal_thinking"`
	Icon                    string   `json:"icon"`
	Summary                 string   `json:"summary"`
}

// registry is the single source of truth for supported models and their metadata.
// Ordering determines the canonical output order for group aliases such as "all" and "4".
var registry = []Spec{
	{
		ID:                      "gemini-3.8-flash",
		Aliases:                 []string{"3.8", "gemini-3.8"},
		Groups:                  []string{"all", "generations", "flash"},
		Tier:                    TierStable,
		SupportsMinimalThinking: false,
		Icon:                    "🚀",
		Summary:                 "Fast timeline navigation and pure transcript triage",
	},
	{
		ID:                      "gemini-4-hydrogen",
		Aliases:                 []string{"hydrogen", "4-hydrogen"},
		Groups:                  []string{"all", "generations", "4", "gemini-4", "flash"},
		Tier:                    TierStable,
		SupportsMinimalThinking: true,
		Icon:                    "⚡",
		Summary:                 "Fastest Gemini 4 model (default); supports minimal thinking",
	},
	{
		ID:                      "gemini-4-argon",
		Aliases:                 []string{"argon", "4-argon"},
		Groups:                  []string{"all", "generations", "4", "gemini-4"},
		Tier:                    TierStable,
		SupportsMinimalThinking: false,
		Icon:                    "✦",
		Summary:                 "Highest token efficiency on long and pure-visual footage",
	},
	{
		ID:                      "gemini-4-carbon",
		Aliases:                 []string{"carbon", "4-carbon"},
		Groups:                  []string{"all", "generations", "4", "gemini-4"},
		Tier:                    TierStable,
		SupportsMinimalThinking: false,
		Icon:                    "💎",
		Summary:                 "Deep multi-hop visual inspection and fine-grained timestamps",
	},
	{
		ID:                      "gemini-4-neon",
		Aliases:                 []string{"neon", "4-neon"},
		Groups:                  []string{"all", "generations", "4", "gemini-4"},
		Tier:                    TierStable,
		SupportsMinimalThinking: false,
		Icon:                    "✨",
		Summary:                 "Frontier Gemini 4 narrative synthesis and timestamp accuracy",
	},
	{
		ID:                      "gemini-helium",
		Aliases:                 []string{"helium"},
		Groups:                  []string{"all", "generations", "flash"},
		Tier:                    TierStable,
		SupportsMinimalThinking: true,
		Icon:                    "🎈",
		Summary:                 "Ultra-fast flash-tier model with lean tokens; supports minimal thinking",
	},
	{
		ID:                      "gemini-3.5-flash-lite",
		Aliases:                 []string{"3.5", "lite", "3.5-lite"},
		Groups:                  []string{"lite"},
		Tier:                    TierStable,
		SupportsMinimalThinking: true,
		Icon:                    "🔷",
		Summary:                 "High-throughput lite tier; supports minimal thinking",
	},
}

// All returns a deep copy of all registered models in canonical order.
func All() []Spec {
	out := make([]Spec, len(registry))
	for i, spec := range registry {
		out[i] = cloneSpec(spec)
	}
	return out
}

// ByGroup returns all registered models belonging to group (case-insensitive).
// Special group names "exp"/"experimental" match TierExperimental models, and
// "all+exp" returns the "all" group followed by any TierExperimental models.
func ByGroup(group string) []Spec {
	target := strings.ToLower(strings.TrimSpace(group))
	if target == "" {
		return All()
	}

	var matched []Spec
	seen := make(map[string]bool)
	appendUnique := func(spec Spec) {
		if !seen[spec.ID] {
			seen[spec.ID] = true
			matched = append(matched, cloneSpec(spec))
		}
	}

	switch target {
	case "exp", "experimental":
		for _, spec := range registry {
			if spec.Tier == TierExperimental {
				appendUnique(spec)
			}
		}
		return matched
	case "all+exp":
		for _, spec := range ByGroup("all") {
			appendUnique(spec)
		}
		for _, spec := range ByGroup("exp") {
			appendUnique(spec)
		}
		return matched
	}

	for _, spec := range registry {
		for _, candidate := range spec.Groups {
			if strings.EqualFold(candidate, target) {
				appendUnique(spec)
				break
			}
		}
	}
	return matched
}

// Find looks up a registered model by canonical ID or alias (case-insensitive).
func Find(idOrAlias string) (Spec, bool) {
	needle := strings.ToLower(strings.TrimSpace(idOrAlias))
	if needle == "" {
		return Spec{}, false
	}
	for _, spec := range registry {
		if strings.ToLower(spec.ID) == needle {
			return cloneSpec(spec), true
		}
		for _, alias := range spec.Aliases {
			if strings.ToLower(alias) == needle {
				return cloneSpec(spec), true
			}
		}
	}
	return Spec{}, false
}

// CanonicalID resolves a registered alias to its canonical model ID.
// Unregistered model IDs are returned trimmed as-is so new or preview models work without code changes.
func CanonicalID(idOrAlias string) string {
	trimmed := strings.TrimSpace(idOrAlias)
	if spec, ok := Find(trimmed); ok {
		return spec.ID
	}
	return trimmed
}

// Resolve expands a comma-separated list of model IDs, aliases, and group names
// (e.g. "all", "4", "flash", "exp", "carbon,neon") into deduplicated canonical model IDs.
func Resolve(expr string) []string {
	if strings.TrimSpace(expr) == "" {
		return nil
	}
	var resolved []string
	seen := make(map[string]bool)
	add := func(ids ...string) {
		for _, id := range ids {
			if id != "" && !seen[id] {
				seen[id] = true
				resolved = append(resolved, id)
			}
		}
	}

	for _, rawItem := range strings.Split(expr, ",") {
		item := strings.TrimSpace(rawItem)
		if item == "" {
			continue
		}
		// Prefer exact model/alias match before checking group names (e.g. "lite" is both alias and group).
		if spec, ok := Find(item); ok {
			add(spec.ID)
			continue
		}
		if groupSpecs := ByGroup(item); len(groupSpecs) > 0 {
			for _, spec := range groupSpecs {
				add(spec.ID)
			}
			continue
		}
		lower := strings.ToLower(item)
		if lower == "exp" || lower == "experimental" {
			// Known empty experimental group should not be treated as a literal model ID.
			continue
		}
		add(item)
	}
	return resolved
}

// SupportsMinimalThinking reports whether modelID is known to accept ThinkingLevelMinimal.
// Unknown or ad-hoc model IDs return true so newly released models are not blocked client-side.
func SupportsMinimalThinking(modelID string) bool {
	if spec, ok := Find(modelID); ok {
		return spec.SupportsMinimalThinking
	}
	lower := strings.ToLower(strings.TrimSpace(modelID))
	for _, spec := range registry {
		if strings.HasPrefix(lower, strings.ToLower(spec.ID)+"-") {
			return spec.SupportsMinimalThinking
		}
	}
	return true
}

// Icon returns the terminal display icon for modelID, or DefaultIcon for unregistered models.
func Icon(modelID string) string {
	if spec, ok := Find(modelID); ok && spec.Icon != "" {
		return spec.Icon
	}
	lower := strings.ToLower(strings.TrimSpace(modelID))
	for _, spec := range registry {
		if strings.HasPrefix(lower, strings.ToLower(spec.ID)+"-") && spec.Icon != "" {
			return spec.Icon
		}
	}
	return DefaultIcon
}

// SupportedIDsSummary returns a comma-separated list of canonical registered model IDs for CLI help text.
func SupportedIDsSummary() string {
	ids := make([]string, len(registry))
	for i, spec := range registry {
		ids[i] = spec.ID
	}
	return strings.Join(ids, ", ")
}

func cloneSpec(spec Spec) Spec {
	spec.Aliases = slices.Clone(spec.Aliases)
	spec.Groups = slices.Clone(spec.Groups)
	return spec
}
