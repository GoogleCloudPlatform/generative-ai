# Implementation Spec: CI Spelling & Naming Convention Fixes (`check-spelling`)

> [!IMPORTANT]
> **Context Note for the Coding Agent — `AGENTS.md` vs. Recent PRs:**
> The `AGENTS.md` file in the repository root is slightly out of date relative to the most recent PRs merged into the codebase. Specifically:
> - **Joiner Pool Exhaustion (`internal/services/joiner.go` & `internal/services/joiner_test.go`):** On `models.ErrLicensesExhausted`, `grantBatch` now fetches usage stats for observability (`reported_available`) and **retries remaining users in the batch 1-by-1** (rather than slicing/trimming the batch to `available`), so that no-op grants for already-licensed users do not strand available seats before spilling to the next subscription pool.
> - **Additional Flags & Signatures:** `DIRECT_LAW`, `GC_SKIP_GROUP_EVAL`, and `VERBOSE` have been added, and `GeminiClient.FetchLicenseConfigIndex` takes `(ctx, billingAccountID, directLaw)`.
> - **Always treat the actual `.go` source and test files as the source of truth** (do not revert any recent `joiner.go` or `joiner_test.go` logic to match outdated prose in `AGENTS.md`).

## 1. Objective & Context

Pull requests into the public `GoogleCloudPlatform/generative-ai` repository run an automated GitHub Actions `check-spelling` workflow (`.github/workflows/spelling.yaml`) that scans all lines of code, comments, and documentation against `.github/actions/spelling/line_forbidden.patterns`.

Currently, files in `search/gemini-enterprise/group-licensing` fail the CI check due to **4 forbidden regex patterns**:
1. **`Should be Google Cloud`** (`\s[Gg][Cc][Pp]\s` — whitespace-bounded `GCP`, plus consistency cleanup of `(GCP)` and `**GCP`).
2. **`Should be Gemini`** (`\sgemini\s\w` — lowercase `gemini` preceded by whitespace and followed by whitespace + word character, which matches struct field and constructor parameter declarations like `gemini ports.GeminiClient`).
3. **`Should be Gemini Enterprise`** (`[Aa]gent\s?[Ss]pace` — case-sensitive on `A`/`a` and `S`/`s`, matching mixed-case `Agentspace` and lowercase `agentspace` in Go constant identifiers, test names, and prose).
4. **`Should be nonexistent`** (`\b[Nn]o[nt][- ]existent\b` — hyphenated `non-existent` in test fixtures).

> [!CAUTION]
> **CRITICAL RULE — DO NOT CHANGE API ENUM STRING LITERALS:**
> In `internal/models/enums.go` (and in JSON test fixtures / docs), the Discovery Engine API enum string values `"SUBSCRIPTION_TIER_AGENTSPACE_BUSINESS"` and `"SUBSCRIPTION_TIER_AGENTSPACE_STARTER"` are official, hard-coded API specification values (and are all-uppercase, which does **not** trigger `[Aa]gent\s?[Ss]pace`).
> - **DO** rename the Go constant identifiers (`SKUAgentspaceBusiness` -> `SKUGeminiBusiness` and `SKUAgentspaceStarter` -> `SKUGeminiBusinessStarter`).
> - **DO NOT** modify the string literal values `"SUBSCRIPTION_TIER_AGENTSPACE_BUSINESS"` or `"SUBSCRIPTION_TIER_AGENTSPACE_STARTER"` anywhere in code, tests, or documentation!

---

## 2. Step-by-Step File Changes

### Step 2.1: `internal/models/enums.go`
Rename the two Go `SKU` constant identifiers from `SKUAgentspaceBusiness` / `SKUAgentspaceStarter` to `SKUGeminiBusiness` / `SKUGeminiBusinessStarter` while keeping their string literal values **unchanged**:

1. **Lines 28–29 (in `const` block):**
   ```go
   	SKUGeminiBusiness        SKU = "SUBSCRIPTION_TIER_AGENTSPACE_BUSINESS"  // Gemini Business tier.
   	SKUGeminiBusinessStarter SKU = "SUBSCRIPTION_TIER_AGENTSPACE_STARTER"   // Gemini Business Starter tier.
   ```
2. **Lines 48–49 (in `skuPrecedence` map):**
   ```go
   	SKUGeminiBusiness:        9,
   	SKUGeminiBusinessStarter: 8,
   ```

---

### Step 2.2: `internal/models/enums_test.go`
Update all references to the renamed Go constants and replace `"agentspace..."` in test case name strings (use capital `"Gemini..."` or `"gemini_business"` so you do not trip `\sgemini\s\w`):

1. **In `TestSKU_IsValid` (lines 35–36):**
   ```go
   		{"Gemini Business is valid", SKUGeminiBusiness, true},
   		{"Gemini Business Starter is valid", SKUGeminiBusinessStarter, true},
   ```
2. **In `TestSKU_Precedence` (lines 67–68):**
   ```go
   		{"Gemini Business has precedence 9", SKUGeminiBusiness, 9},
   		{"Gemini Business Starter has precedence 8", SKUGeminiBusinessStarter, 8},
   ```
3. **In `TestSKU_PrecedenceOrdering` (lines 94–95):**
   ```go
   		SKUGeminiBusiness,
   		SKUGeminiBusinessStarter,
   ```
4. **In `TestSKU_HasHigherPrecedenceThan` (lines 122–136):**
   ```go
   		{"search_and_assistant > enterprise", SKUSearchAndAssistant, SKUEnterprise, true},
   		{"search_and_assistant > gemini_business", SKUSearchAndAssistant, SKUGeminiBusiness, true},
   		{"search_and_assistant > frontline_worker", SKUSearchAndAssistant, SKUFrontlineWorker, true},
   		{"enterprise > gemini_business", SKUEnterprise, SKUGeminiBusiness, true},
   		{"enterprise > frontline_worker", SKUEnterprise, SKUFrontlineWorker, true},
   		{"search > gemini_business", SKUSearch, SKUGeminiBusiness, true},
   		{"notebook_lm > gemini_business", SKUNotebookLM, SKUGeminiBusiness, true},
   		{"gemini_business > frontline_worker", SKUGeminiBusiness, SKUFrontlineWorker, true},
   		{"gemini_business_starter above enterprise_emerging", SKUGeminiBusinessStarter, SKUEnterpriseEmerging, true},
   		{"frontline_starter above enterprise_emerging", SKUFrontlineStarter, SKUEnterpriseEmerging, true},
   		{"enterprise_emerging > edu_pro", SKUEnterpriseEmerging, SKUEduPro, true},
   		{"edu_pro > edu", SKUEduPro, SKUEdu, true},
   		{"edu > edu_pro_emerging", SKUEdu, SKUEduProEmerging, true},
   		{"edu_pro_emerging > edu_emerging", SKUEduProEmerging, SKUEduEmerging, true},
   		{"frontline_worker not > enterprise", SKUFrontlineWorker, SKUEnterprise, false},
   		{"gemini_business not > search", SKUGeminiBusiness, SKUSearch, false},
   ```

---

### Step 2.3: `internal/services/gc.go`
Fix both the `\sgemini\s\w` pattern (struct field and constructor parameter named `gemini`) and the `\s[Gg][Cc][Pp]\s` comment:

1. **Lines 37–49 (`GCService` struct and `NewGCService` constructor):**
   Rename field and parameter `gemini` to `geminiClient`:
   ```go
   type GCService struct {
   	idp          ports.IdpClient
   	geminiClient ports.GeminiClient
   }

   // NewGCService constructs a GCService wired to the supplied port
   // implementations. Logging is provided per-request via middleware.LoggerFromContext.
   func NewGCService(idp ports.IdpClient, geminiClient ports.GeminiClient) *GCService {
   	return &GCService{
   		idp:          idp,
   		geminiClient: geminiClient,
   	}
   }
   ```
2. **Line 129 (`processProject` doc comment):**
   Replace `GCP` with `Google Cloud`:
   ```go
   // processProject pages through all licensed users for a single Google Cloud project and
   ```
3. **Lines 165 & 198 (method calls on `s.gemini`):**
   Update both `s.gemini.` references in `processProject` to `s.geminiClient.`:
   - Line 165: `licenses, next, err := s.geminiClient.ListUserLicenses(ctx, projectID, location, pageToken)`
   - Line 198: `if err := s.geminiClient.BatchUpdateUserLicenses(ctx, projectID, location, chunk); err != nil {`

---

### Step 2.4: `internal/services/joiner.go`
Fix both the `\sgemini\s\w` pattern (struct field and constructor parameter named `gemini`) and the `\s[Gg][Cc][Pp]\s` comment:

1. **Lines 36–50 (`JoinerService` struct and `NewJoinerService` constructor):**
   Rename field and parameter `gemini` to `geminiClient`:
   ```go
   type JoinerService struct {
   	idp          ports.IdpClient
   	geminiClient ports.GeminiClient
   	rm           ports.ResourceManagerClient
   }

   // NewJoinerService constructs a JoinerService wired to the supplied port
   // implementations. Logging is provided per-request via middleware.LoggerFromContext.
   func NewJoinerService(idp ports.IdpClient, geminiClient ports.GeminiClient, rm ports.ResourceManagerClient) *JoinerService {
   	return &JoinerService{
   		idp:          idp,
   		geminiClient: geminiClient,
   		rm:           rm,
   	}
   }
   ```
2. **Line 155 (`processProject` doc comment):**
   Replace `GCP` with `Google Cloud`:
   ```go
   // processProject enumerates all configured groups for a single Google Cloud project,
   ```
3. **Lines 76, 280, 293, 315 (method calls on `s.gemini`):**
   Update all four `s.gemini.` references to `s.geminiClient.`:
   - Line 76: `licenseIndex, err := s.geminiClient.FetchLicenseConfigIndex(ctx, cfg.BillingAccountID, directLaw)`
   - Line 280: `if batchErr := s.geminiClient.BatchUpdateUserLicenses(ctx, projectID, location, batch); batchErr == nil {`
   - Line 293: `usageStats, statsErr := s.geminiClient.FetchLicenseUsageStats(ctx, projectNumber, location)`
   - Line 315: `if retryErr := s.geminiClient.BatchUpdateUserLicenses(ctx, projectID, location, []models.LicenseUpdate{u}); retryErr != nil {`

---

### Step 2.5: `internal/services/gc_test.go`
Replace all **17 occurrences** of `models.SKUAgentspaceBusiness` with `models.SKUGeminiBusiness` (on lines 79, 127, 177, 225, 270, 321, 364, 408, 436, 490, 535, 568, 596, 636, 682, 726, and 764).

---

### Step 2.6: `internal/services/joiner_test.go`
1. Replace all **12 occurrences** of `models.SKUAgentspaceBusiness` with `models.SKUGeminiBusiness` (on lines 58, 116, 159, 188, 215, 248, 287, 336, 373, 400, 442, and 833).
2. **Line 915 (in `TestJoinerService_Run_DirectLaw_SubscriptionIDNotFound`):**
   Replace `"non-existent-sub-id"` with `"nonexistent-sub-id"` (fixes `\b[Nn]o[nt][- ]existent\b`):
   ```go
   		subID     = "nonexistent-sub-id"
   ```

---

### Step 2.7: `internal/config/config.go`
Replace all **5 occurrences** of `GCP` (4 comments + 1 validation error string) with `Google Cloud`:

- **Line 29:**
  ```go
  // validProjectID matches Google Cloud project IDs: 6–30 chars, starts with a lowercase
  ```
- **Line 39:**
  ```go
  // a given Google Cloud project.
  ```
- **Line 48:**
  ```go
  // single Google Cloud project. Each entry describes one tier of entitlement.
  ```
- **Line 57:**
  ```go
  // file. Projects keys are Google Cloud project IDs.
  ```
- **Line 103:**
  ```go
  			return fmt.Errorf("project %q is not a valid Google Cloud project ID: %w", projectID, models.ErrConfigInvalid)
  ```

---

### Step 2.8: `internal/models/constants.go`, `internal/models/types.go`, & `internal/ports/resourcemanager.go`
Replace `GCP` with `Google Cloud` in comments:

1. **`internal/models/constants.go` (line 21):**
   ```go
   	// is mounted from Google Cloud Secret Manager.
   ```
2. **`internal/models/types.go` (line 63):**
   ```go
   	// ProjectNumber is the numeric Google Cloud project number (e.g. "415104041262"), not
   ```
3. **`internal/ports/resourcemanager.go` (line 22):**
   ```go
   // Google Cloud project metadata. Concrete adapter implementations live in
   ```

---

### Step 2.9: Documentation & Config Files (`README.md`, `AGENTS.md`, `docs/PRD.md`, `docs/TDD.md`, `.gitignore`)
Replace all `GCP` and `Agentspace` prose occurrences as follows:

1. **`README.md`:**
   - **Line 48:** Replace `**GCP Secret Manager**` with `**Google Cloud Secret Manager**`
   - **Line 81:** Replace `The GCP billing account ID` with `The Google Cloud billing account ID`
   - **Line 82:** Replace `Map of GCP project ID` with `Map of Google Cloud project ID`
   - **Line 109:** Replace `- Discovery Engine API (GCP)` with `- Discovery Engine API (Google Cloud)`
   - **Line 110:** Replace `- Resource Manager API (GCP)` with `- Resource Manager API (Google Cloud)`

2. **`AGENTS.md`:**
   - **Line 175 (CI forbidden pattern fix):** Replace `- Do not add integration tests or tests that require GCP credentials.` with `- Do not add integration tests or tests that require Google Cloud credentials.`
   - **Sync outdated sections in `AGENTS.md` with recent PRs:**
     - **Line 79 (`GeminiClient` interface):** Update `FetchLicenseConfigIndex(ctx context.Context, billingAccountID string) (models.LicenseConfigIndex, error)` to `FetchLicenseConfigIndex(ctx context.Context, billingAccountID string, directLaw bool) (models.LicenseConfigIndex, error)`.
     - **Line 105 (Joiner workflow step 5):** Update to: `5. On ErrLicensesExhausted: call FetchLicenseUsageStats for observability, retry remaining users in the batch 1-by-1 so no-op grants do not strand available seats, and carry ungranted remainder to the next subscription pool in the slice. After all pools exhausted, soft-fail remaining users (licenses_soft_failed in summary log). Exit 0.`
     - **Line 124 (Error handling table for `ErrLicensesExhausted`):** Update behavior to: `Fetch usage stats, retry 1-by-1, spill to next pool, WARN log, exit 0`.
     - **Lines 161–166 (Environment variables table):** Add `DIRECT_LAW` (`No`, `false`), `GC_SKIP_GROUP_EVAL` (`No`, `false`), and `VERBOSE` (`No`, `false`).

3. **`docs/PRD.md`:**
   - **Line 57:** Replace:
     ```markdown
     * **FR-02:** The system MUST support multiple distinct mappings within the same GCP Project. This also needs to be scalable across multiple GCP Projects.
     ```
     with:
     ```markdown
     * **FR-02:** The system MUST support multiple distinct mappings within the same Google Cloud Project. This also needs to be scalable across multiple Google Cloud Projects.
     ```
   - **Line 80:** Replace:
     ```markdown
     * **License Type:** Customer should be on Gemini Enterprise subscription licensing SKUs (not on the legacy Agentspace licensing mechanism).
     ```
     with:
     ```markdown
     * **License Type:** Customer should be on Gemini Enterprise subscription licensing SKUs (not on the legacy licensing mechanism that predates Gemini Enterprise).
     ```

4. **`docs/TDD.md`:**
   - **Line 27:** Replace `persisted to GCP Secret Manager.` with `persisted to Google Cloud Secret Manager.`
   - **Line 69:** Replace `The GCP billing account ID` with `The Google Cloud billing account ID`
   - **Line 70:** Replace `Map of GCP project ID` with `Map of Google Cloud project ID`

5. **`.gitignore`:**
   - **Line 43:** Replace `# GCP CLI artifacts` with `# Google Cloud CLI artifacts`

---

## 3. Verification Checklist

Run the following commands to verify that all tests compile and pass and that zero forbidden patterns remain in the repository:

```bash
# 1. Run all unit tests and static analysis
go test -v ./...
go vet ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /tmp/job ./cmd/job

# 2. Verify zero matches for the 4 CI check-spelling forbidden patterns across all files
perl -e '
  my @files = `find . -type f -not -path "./.git/*"`;
  chomp @files;
  my $hits = 0;
  for my $f (@files) {
    open(my $fh, "<", $f) or next;
    my $ln = 0;
    while (<$fh>) {
      $ln++;
      if (/\s[Gg][Cc][Pp]\s/ || /\sgemini\s\w/ || /[Aa]gent\s?[Ss]pace/ || /\b[Nn]o[nt][- ]existent\b/) {
        print "$f:$ln: $& -> $_";
        $hits++;
      }
    }
  }
  die "Found $hits forbidden pattern hits!\n" if $hits > 0;
  print "SUCCESS: 0 forbidden pattern hits found.\n";
'
```
