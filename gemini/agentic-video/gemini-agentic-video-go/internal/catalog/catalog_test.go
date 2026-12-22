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

package catalog

import (
	"testing"
)

func TestCatalogScenarios(t *testing.T) {
	if len(Scenarios) < 6 {
		t.Fatalf("len(Scenarios) = %d, want at least 6", len(Scenarios))
	}

	for i := 1; i <= len(Scenarios); i++ {
		scenario, err := Find(i)
		if err != nil {
			t.Errorf("Find(%d) error = %v, want nil", i, err)
			continue
		}
		if scenario.ID != i {
			t.Errorf("Find(%d).ID = %d, want %d", i, scenario.ID, i)
		}
		if scenario.Title == "" {
			t.Errorf("Find(%d).Title is empty, want non-empty string", i)
		}
	}

	// Test invalid scenario ID returns an error
	if _, err := Find(999); err == nil {
		t.Errorf("Find(999) error = nil, want non-nil")
	}
}

func TestResolveBenchmarks(t *testing.T) {
	suite, err := ResolveBenchmarks("")
	if err != nil {
		t.Fatalf("ResolveBenchmarks(%q) error = %v, want nil", "", err)
	}
	if len(suite) != 3 || suite[0].ID != 4 || suite[1].ID != 1 || suite[2].ID != 3 {
		t.Errorf("ResolveBenchmarks(%q) IDs = %v, want [4, 1, 3]", "", []int{suite[0].ID, suite[1].ID, suite[2].ID})
	}

	subset, err := ResolveBenchmarks("shorts,trailcam,4")
	if err != nil {
		t.Fatalf("ResolveBenchmarks(%q) error = %v, want nil", "shorts,trailcam,4", err)
	}
	if len(subset) != 2 || subset[0].ID != 4 || subset[1].ID != 3 {
		t.Errorf("ResolveBenchmarks(%q) = %+v, want scenarios 4 and 3 deduplicated", "shorts,trailcam,4", subset)
	}

	if _, err := ResolveBenchmarks("5"); err == nil {
		t.Errorf("ResolveBenchmarks(%q) error = nil, want error for multi-video scenario", "5")
	}
	if _, err := ResolveBenchmarks("nonexistent"); err == nil {
		t.Errorf("ResolveBenchmarks(%q) error = nil, want error for unknown scenario", "nonexistent")
	}
}
