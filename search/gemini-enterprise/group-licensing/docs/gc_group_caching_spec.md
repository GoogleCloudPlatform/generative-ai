# Implementation Spec: Garbage Collection Group Membership Caching (`GC_GROUP_CACHING_MODE`)

> [!IMPORTANT]
> **Context Note for the Coding Agent — `AGENTS.md` vs. Recent PRs:**
> The `AGENTS.md` file in the repository root may be slightly out of date relative to the most recent PRs merged into the codebase (such as `DIRECT_LAW`, `GC_SKIP_GROUP_EVAL`, `VERBOSE`, `FetchLicenseConfigIndex` taking `directLaw bool`, and Joiner's 1-by-1 retry fallback on `ErrLicensesExhausted` in `internal/services/joiner.go` and `internal/services/joiner_test.go`).
> **Always treat the actual `.go` source and test files as the source of truth** when `AGENTS.md` or `docs/TDD.md` differs from the code.

## 1. Objective & Context

We are optimizing the **Garbage Collection (`garbage_collection`)** workflow in this Hexagonal Go project (`github.com/GoogleCloudPlatform/generative-ai/search/gemini-enterprise/group-licensing`) for enterprise customers with 150,000+ licensed users.

Currently, `GCService` evaluates group entitlement by calling `IdpClient.HasMember` sequentially for every active user across every configured group ($O(\text{Users} \times \text{Groups})$ REST calls). At 150,000+ users, this is too slow and triggers HTTP 503 resource exhaustion on the Cloud Identity Admin SDK backend.

### Mandatory Pre-Read for the Coding Agent
Before making any changes, read:
1. `docs/TDD.md`
2. `AGENTS.md` (keeping in mind the Context Note above)
3. `internal/models/constants.go`
4. `internal/config/job_settings.go` & `internal/config/job_settings_test.go`
5. `internal/models/dto/sync.go`
6. `cmd/job/main.go`
7. `internal/services/gc.go` & `internal/services/gc_test.go`

---

## 2. Architectural Requirements

1. **Increase `MaxPagesPerGroup` from `500` to `5000`** in `internal/models/constants.go`:
   - `MembersListPageSize` is `200` (the Admin SDK `members.list` maximum). Raising `MaxPagesPerGroup` to `5000` raises the per-group member enumeration ceiling from 100,000 to **1,000,000 members** (and raises the GC license listing safety cap from 500,000 to 5,000,000 licenses).
2. **Add Boolean Environment Variable `GC_GROUP_CACHING_MODE` (default `false`)**:
   - Parsed in `internal/config/job_settings.go` using `strconv.ParseBool`, matching the exact pattern of `DRY_RUN`, `DIRECT_LAW`, and `GC_SKIP_GROUP_EVAL`.
   - Propagated through `cmd/job/main.go`, `dto.SyncRemoveRequest`, `dto.SyncRemoveResponse`, and `GCService.Run`.
3. **Hybrid Pre-Fetch + Fallback Strategy (Option A)**:
   - **`GC_GROUP_CACHING_MODE=false` (Default):** Legacy behavior. `ListMembers` is never called by GC; every non-stale user is checked via `HasMember`.
   - **`GC_GROUP_CACHING_MODE=true` (when `GC_SKIP_GROUP_EVAL=false`):**
     - **Pre-fetch phase:** Before evaluating users in a project, pre-fetch all unique configured groups in `projectCfg` by paging through `s.idp.ListMembers(ctx, groupEmail, pageToken)` (up to `models.MaxPagesPerGroup`).
     - **Task-level cache reuse:** Instantiate the cache once in `GCService.Run` (`type groupMemberCache map[string]map[string]bool`) and pass it to `processProject` so that if the same group email appears multiple times in a project or across multiple projects assigned to the same task, `ListMembers` is only called **once** per unique group.
     - **Filter member types:** Only cache members where `m.Type == models.MemberTypeUser` (ignore `models.MemberTypeGroup`, matching `JoinerService.collectGroupMembers`).
     - **Case-Insensitive & Whitespace-Normalized Matching:** Cloud Identity group member emails and Discovery Engine `UserLicense.UserEmail` principals can differ in casing (e.g., `Alice.Smith@Example.com` vs. `alice.smith@example.com`) or leading/trailing whitespace. Normalize both group emails and user emails using `strings.ToLower(strings.TrimSpace(email))` when writing to and reading from `groupMemberCache`.
     - **Evaluation phase (`shouldRevoke`):**
       1. Run the **staleness check** first (if `thresholdDays > 0`). If stale, return `true, nil` immediately (short-circuit).
       2. Check **`gcSkipGroupEval`**. If `true`, return `false, nil` immediately (short-circuit; also do not pre-fetch groups in `processProject` when `gcSkipGroupEval` is `true`).
       3. **Cache lookup (if `groupCache != nil`):** Check if `normalizeEmail(license.UserEmail)` is present in `groupCache[normalizeEmail(groupEmail)]` for any group in `projectCfg`.
          - **Cache Hit:** Return `false, nil` immediately (user is entitled; keep license; **do not** call `HasMember`).
          - **Cache Miss:** Do **not** revoke immediately. Fall through to step 4.
       4. **Fallback `HasMember` check:** Execute the existing `s.idp.HasMember(ctx, groupEmail, license.UserEmail)` loop across all groups in `projectCfg` using the original un-normalized `groupEmail` and `license.UserEmail`. Preserve `models.ErrInvalidMemberKey` soft-failure handling and `problematic_username` warning logs.
4. **Strict Layering & PII Compliance**:
   - Do **not** modify `internal/ports/` or `internal/adapters/`. `ListMembers` is already part of `ports.IdpClient`.
   - Never log user email addresses at `INFO` or above (except the existing `problematic_username` warning on `ErrInvalidMemberKey`).

---

## 3. Step-by-Step File Changes

### Step 3.1: `internal/models/constants.go`
Update `MaxPagesPerGroup` from `500` to `5000`:

```go
	// MaxPagesPerGroup is the maximum number of pages fetched per group or
	// license listing in a single workflow run. If exceeded, the loop logs a
	// warning and stops processing further pages rather than failing the run —
	// partial results are preferable to a full job failure for a scheduled
	// reconciliation job.
	MaxPagesPerGroup = 5000
```

---

### Step 3.2: `internal/config/job_settings.go`
1. Add `GCGroupCachingMode bool` to `JobSettings`:
```go
type JobSettings struct {
	JobType            models.WorkflowType
	DryRun             bool
	DirectLaw          bool
	GCSkipGroupEval    bool
	GCGroupCachingMode bool
	TaskIndex          int
	TaskCount          int
}
```
2. In `LoadJobSettings()`, parse `GC_GROUP_CACHING_MODE` right after `GC_SKIP_GROUP_EVAL`:
```go
	// GC_GROUP_CACHING_MODE — optional, default false.
	gcGroupCachingMode := false
	if raw := os.Getenv("GC_GROUP_CACHING_MODE"); raw != "" {
		var err error
		gcGroupCachingMode, err = strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("GC_GROUP_CACHING_MODE %q is not a valid boolean: %w", raw, models.ErrConfigInvalid)
		}
	}
```
3. Populate `GCGroupCachingMode: gcGroupCachingMode` in the returned `&JobSettings{...}` struct literal.

---

### Step 3.3: `internal/config/job_settings_test.go`
1. In `TestLoadJobSettings`, add `"GC_GROUP_CACHING_MODE"` to the slice of environment variables cleared before each sub-test:
```go
for _, key := range []string{"JOB_TYPE", "DRY_RUN", "DIRECT_LAW", "GC_SKIP_GROUP_EVAL", "GC_GROUP_CACHING_MODE", "CLOUD_RUN_TASK_INDEX", "CLOUD_RUN_TASK_COUNT"} {
	t.Setenv(key, "")
}
```
2. Add three test cases to the `tests` table in `TestLoadJobSettings`:
   - `"happy path: GC_GROUP_CACHING_MODE explicitly set to true"` (`JOB_TYPE: "garbage_collection"`, `GC_GROUP_CACHING_MODE: "true"` -> `GCGroupCachingMode: true`)
   - `"happy path: GC_GROUP_CACHING_MODE explicitly set to false"` (`JOB_TYPE: "garbage_collection"`, `GC_GROUP_CACHING_MODE: "false"` -> `GCGroupCachingMode: false`)
   - `"invalid GC_GROUP_CACHING_MODE value returns ErrConfigInvalid"` (`JOB_TYPE: "garbage_collection"`, `GC_GROUP_CACHING_MODE: "not-a-bool"` -> `wantErr: models.ErrConfigInvalid`)

---

### Step 3.4: `internal/models/dto/sync.go`
Add `GCGroupCachingMode` to `SyncRemoveRequest` and `SyncRemoveResponse`:

```go
// SyncRemoveRequest is the HTTP request body for POST /sync/remove.
type SyncRemoveRequest struct {
	// DryRun overrides the config-level dry_run setting when present.
	DryRun             *bool `json:"dry_run,omitempty"`
	DirectLaw          *bool `json:"direct_law,omitempty"`
	GCSkipGroupEval    *bool `json:"gc_skip_group_eval,omitempty"`
	GCGroupCachingMode *bool `json:"gc_group_caching_mode,omitempty"`
}
```

```go
// SyncRemoveResponse is the HTTP response body for POST /sync/remove.
type SyncRemoveResponse struct {
	RequestID          string `json:"request_id"`
	LicensesRevoked    int    `json:"licenses_revoked"`
	UsersEvaluated     int    `json:"users_evaluated"`
	DryRun             bool   `json:"dry_run"`
	DirectLaw          bool   `json:"direct_law"`
	GCSkipGroupEval    bool   `json:"gc_skip_group_eval"`
	GCGroupCachingMode bool   `json:"gc_group_caching_mode"`
}
```

---

### Step 3.5: `cmd/job/main.go`
In `main()`, update the `models.WorkflowGarbageCollection` switch case to pass `GCGroupCachingMode`:

```go
	case models.WorkflowGarbageCollection:
		req := dto.SyncRemoveRequest{
			DryRun:             &settings.DryRun,
			DirectLaw:          &settings.DirectLaw,
			GCSkipGroupEval:    &settings.GCSkipGroupEval,
			GCGroupCachingMode: &settings.GCGroupCachingMode,
		}
		if _, err := services.NewGCService(idpAdapter, geminiAdapter).Run(ctx, cfg, req); err != nil {
			slog.Error("garbage collection workflow failed", slog.Any("error", err))
			os.Exit(1)
		}
```

---

### Step 3.6: `internal/services/gc.go`
1. Add `"strings"` to the import block.
2. Define the normalized cache type and helper:
```go
// groupMemberCache maps a normalized (lowercased, trimmed) group email address
// to a set of normalized user email addresses belonging to that group.
type groupMemberCache map[string]map[string]bool

// normalizeEmail trims leading/trailing whitespace and lowercases an email
// address so that in-memory cache storage and lookups are case-insensitive.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
```
3. In `GCService.Run`:
   - Check `if err := ctx.Err(); err != nil` or let `processProject` handle it as today, and extract `gcGroupCachingMode`:
     ```go
     gcGroupCachingMode := false
     if req.GCGroupCachingMode != nil {
         gcGroupCachingMode = *req.GCGroupCachingMode
     }
     ```
   - Log `slog.Bool("gc_group_caching_mode", gcGroupCachingMode)` in `"garbage collection workflow starting"`, `"project processed"`, and `"garbage collection workflow complete"`.
   - Initialize `var groupCache groupMemberCache` before the project loop when caching is active and group evaluation is not skipped:
     ```go
     var groupCache groupMemberCache
     if gcGroupCachingMode && !gcSkipGroupEval {
         groupCache = make(groupMemberCache)
     }
     ```
   - Pass `groupCache` into `s.processProject(ctx, projectID, projectCfg, cfg.Settings.StalenessThresholdDays, dryRun, gcSkipGroupEval, groupCache)`.
   - Set `GCGroupCachingMode: gcGroupCachingMode` in the returned `dto.SyncRemoveResponse`.

4. Add `prefetchProjectGroups` on `*GCService`:
```go
// prefetchProjectGroups populates groupCache with the flattened USER members
// of every group in projectCfg that has not already been cached during this run.
func (s *GCService) prefetchProjectGroups(ctx context.Context, projectID string, projectCfg config.ProjectConfig, groupCache groupMemberCache) error {
	for _, entry := range projectCfg {
		for _, groupEmail := range entry.Groups {
			normGroup := normalizeEmail(groupEmail)
			if _, alreadyCached := groupCache[normGroup]; alreadyCached {
				continue
			}

			membersSet := make(map[string]bool)
			var pageToken string
			var pageCount int

			for {
				if err := ctx.Err(); err != nil {
					return fmt.Errorf("context cancelled: %w", err)
				}
				if pageCount >= models.MaxPagesPerGroup {
					middleware.LoggerFromContext(ctx).WarnContext(ctx,
						"group member enumeration exceeded page limit during GC prefetch, truncating",
						slog.String("project_id", projectID),
						slog.String("group_email", groupEmail),
						slog.Int("max_pages", models.MaxPagesPerGroup),
					)
					break
				}
				pageCount++

				members, next, err := s.idp.ListMembers(ctx, groupEmail, pageToken)
				if err != nil {
					return fmt.Errorf("project %q group %q: %w", projectID, groupEmail, err)
				}

				for _, m := range members {
					if m.Type != models.MemberTypeUser {
						continue
					}
					if normMember := normalizeEmail(m.Email); normMember != "" {
						membersSet[normMember] = true
					}
				}

				if next == "" {
					break
				}
				pageToken = next
			}

			groupCache[normGroup] = membersSet
		}
	}
	return nil
}
```

5. In `processProject`:
   - Update signature to accept `groupCache groupMemberCache`.
   - At the beginning of `processProject` (before iterating locations), if `groupCache != nil`:
     ```go
     if groupCache != nil {
         if err := s.prefetchProjectGroups(ctx, projectID, projectCfg, groupCache); err != nil {
             return 0, 0, err
         }
     }
     ```
   - Pass `groupCache` into `s.shouldRevoke(ctx, license, projectCfg, thresholdDays, gcSkipGroupEval, groupCache)`.

6. In `shouldRevoke`:
   - Update signature to accept `groupCache groupMemberCache`.
   - After the `if gcSkipGroupEval { return false, nil }` check and **before** the `s.idp.HasMember` loop, check `groupCache`:
     ```go
     // Fast path: when group caching mode is enabled, check the pre-fetched
     // in-memory group membership cache first (case-insensitive). On a cache
     // hit, the user is entitled and no HasMember API call is needed. On a
     // cache miss, fall back to HasMember below to guard against corner cases.
     if groupCache != nil {
         normUser := normalizeEmail(license.UserEmail)
         for _, entry := range projectCfg {
             for _, groupEmail := range entry.Groups {
                 if members, ok := groupCache[normalizeEmail(groupEmail)]; ok && members[normUser] {
                     return false, nil
                 }
             }
         }
     }
     ```

---

### Step 3.7: Unit Tests in `internal/services/gc_test.go`
1. Update any direct calls to `svc.processProject(...)` in existing tests (such as `TestGCService_processProject_PageLimitReached`) to pass `nil` for the new `groupCache` parameter.
2. **Spelling & Naming Convention Note:** Use `models.SKUGeminiBusiness` (or `models.SKUEnterprise`) in all new test fixtures (do **not** use the legacy identifier `SKUAgentspaceBusiness`, and do **not** use `GCP` or lowercase `gemini` in comments/variable declarations, to comply with the repository's `check-spelling` CI check).
3. Add comprehensive unit tests covering `GC_GROUP_CACHING_MODE`:
   - **`TestGCService_Run_GroupCachingMode_CacheHit_SkipsHasMember`:**
     - `GCGroupCachingMode: boolPtr(true)`.
     - `ListMembers` returns active user `active@example.com` (`MemberTypeUser`) and a nested group entry `nested@example.com` (`MemberTypeGroup`).
     - `ListUserLicenses` returns `active@example.com` with recent login.
     - Verify `LicensesRevoked == 0`, `UsersEvaluated == 1`, `resp.GCGroupCachingMode == true`.
     - Verify `idp.AssertNotCalled(t, "HasMember")` and `gemini.AssertNotCalled(t, "BatchUpdateUserLicenses")`.
   - **`TestGCService_Run_GroupCachingMode_CaseInsensitiveAndWhitespace_CacheHit`:**
     - `GCGroupCachingMode: boolPtr(true)`.
     - Project config has group `"  Eng-Team@Example.COM "`.
     - `ListMembers` returns `"  Alice.Smith@Example.COM  "` (`MemberTypeUser`).
     - `ListUserLicenses` returns `"alice.smith@example.com"` with recent login.
     - Verify cache hit: `LicensesRevoked == 0`, `UsersEvaluated == 1`, and `idp.AssertNotCalled(t, "HasMember")`.
   - **`TestGCService_Run_GroupCachingMode_CacheMiss_FallsBackToHasMember_TrueKept`:**
     - `GCGroupCachingMode: boolPtr(true)`.
     - `ListMembers` returns `other@example.com` (so `alias-user@example.com` is a cache miss).
     - `HasMember` is called for `alias-user@example.com` and returns `true, nil`.
     - Verify `LicensesRevoked == 0`, `UsersEvaluated == 1`, and `HasMember` was called once.
   - **`TestGCService_Run_GroupCachingMode_CacheMiss_FallsBackToHasMember_FalseRevoked`:**
     - `GCGroupCachingMode: boolPtr(true)`.
     - `ListMembers` returns empty slice.
     - `HasMember` is called for `removed@example.com` and returns `false, nil`.
     - `BatchUpdateUserLicenses` is called to revoke `removed@example.com`.
     - Verify `LicensesRevoked == 1`, `UsersEvaluated == 1`.
   - **`TestGCService_Run_GroupCachingMode_DuplicateGroupAcrossEntriesOrProjects_FetchedOnce`:**
     - `GCGroupCachingMode: boolPtr(true)`.
     - Two entries/projects reference the same group email (even with different casing, e.g. `"grp@example.com"` and `"GRP@example.com"`).
     - Verify `idp.AssertNumberOfCalls(t, "ListMembers", 1)`.
   - **`TestGCService_Run_GroupCachingMode_MultiPageGroupPrefetch`:**
     - `GCGroupCachingMode: boolPtr(true)`.
     - `ListMembers` paginates across 2 pages (`pageToken = ""` -> `"tok-1"` -> `""`), user on page 2 hits cache without calling `HasMember`.
   - **`TestGCService_Run_GroupCachingMode_ListMembersError_ReturnsError`:**
     - `GCGroupCachingMode: boolPtr(true)`.
     - `ListMembers` returns `models.ErrMemberListFailed`.
     - Verify `Run` returns an error wrapping `models.ErrMemberListFailed` and `ListUserLicenses` / `BatchUpdateUserLicenses` are not called.
   - **`TestGCService_Run_GroupCachingMode_WithGCSkipGroupEval_SkipsPrefetchAndHasMember`:**
     - Both `GCGroupCachingMode: boolPtr(true)` and `GCSkipGroupEval: boolPtr(true)`.
     - Verify neither `ListMembers` nor `HasMember` is called.

---

### Step 3.8: Documentation Updates (`README.md` & `AGENTS.md`)
1. In `README.md` and `AGENTS.md`, add `GC_GROUP_CACHING_MODE` (default `false`) to the Environment Variables table.
2. In `AGENTS.md`, update references to `MaxPagesPerGroup=500` to `MaxPagesPerGroup=5000`.

---

## 4. Verification Checklist
Run the following commands and ensure zero errors or warnings:
```bash
go test -v ./...
go vet ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /tmp/job ./cmd/job
```
