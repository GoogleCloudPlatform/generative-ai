# Reconcile Job Specification

- **Status:** Implemented (rev 4).
- **Date:** 2026-12-04
- **Scope:** A new `JOB_TYPE=reconcile` workflow, plus adapter-level exponential backoff and retry for transient API errors (`429` / `5xx`). The `joiner` and `garbage_collection` service logic does not change.
- **Read first:** [TDD.md](TDD.md) and [PRD.md](PRD.md)
- **Follow-up spec (out of scope here):** [RECONCILE_FALLBACK_SPEC.md](RECONCILE_FALLBACK_SPEC.md) — explicit `fallback_subscription_tier` configuration in `entitlements.json` (overlap protection when the native auto-assign default tier is also configured for groups).

## 1. Summary

`reconcile` is a third workflow in the same binary. On each scheduled run it brings every configured project and location to the state `entitlements.json` describes, in this order:

1. Revoke licenses that are stale or no longer justified by group membership.
2. Downgrade users whose entitled tier dropped.
3. Upgrade users whose entitled tier rose (or who hold an unmanaged license while entitled to a managed tier).
4. Grant licenses to entitled users who have none.

It exists because the `joiner` and `garbage_collection` pair has four problems that neither job can fix alone:

| Problem | Cause |
|---|---|
| Revoke and re-grant loop | GC revokes a stale user who is still in an entitled group. Joiner grants the license back on its next run. |
| Unconfigured fallback users | GC cannot tell an auto-assigned fallback license from a group-granted one. With group evaluation on, it revokes every fallback user. With `GC_SKIP_GROUP_EVAL=true`, it revokes no one for leaving a group. |
| Rewrites | Joiner sends a grant for every group member on every run, which changes `updateTime` on licenses that did not change. |
| Seat reuse | Seats freed by GC are not available to joiner until joiner's next run. |

Reconcile reads billing account license configs, group membership, and current user licenses together. That lets it skip stale users when granting, leave unmanaged licenses alone during membership checks, write only real changes, and free seats before it needs them.

This spec also incorporates the previously designed adapter-level exponential backoff and retry for transient `429` and `5xx` errors (section 9.2), fulfilling TDD section 7 for large enterprise runs.

## 2. Goals and non-goals

**Goals**

- One job on one schedule (starting at every 6 hours), reconciling each project and location.
- No revoke and re-grant loop for stale users.
- No write to a license that is already correct.
- Retain Joiner's Billing Account and Resource Manager lookup pipeline, including multi-pool resolution per SKU.
- Self-contained implementation: `reconcile.go` and `reconcile_test.go` have zero dependency on functions or helpers defined in `joiner.go`, `gc.go`, or their test files, so the legacy jobs can be deleted later without touching reconcile.
- Safe coexistence if the legacy jobs are left running against the same project by mistake (section 10).
- Automatic exponential backoff with jitter for transient `429` / `5xx` API errors in the adapter layer.
- Runs from an existing `entitlements.json` with no schema changes and with the existing service account.

**Non-goals**

- Changing the service-layer behavior, flags, or logs of `joiner` or `garbage_collection` (both automatically gain adapter-level transient retry without changing their contracts or existing tests).
- Explicit `fallback_subscription_tier` configuration in `entitlements.json` (deferred to a follow-up spec).
- New ports, external APIs, third-party Go dependencies (`go.mod` unchanged), IAM roles, or persistent state.
- Assigning an unconfigured fallback tier. Native auto-assign handles that at the user's next sign-in.
- Deleting user license records. Deletion resets `createTime` and loses user metadata.
- Exposing `NO_LICENSE_ATTEMPTED_LOGIN` as a domain state. The adapter's state mapping stays as it is.

## 3. Observed API behavior

Reconcile's rules depend on the Discovery Engine behavior below, observed on 2026-11-30 unless noted.

| # | Scenario | Observed |
|---|---|---|
| B1 | A user with no license record tries to sign in | A record is created in state `NO_LICENSE_ATTEMPTED_LOGIN`. `createTime` and `updateTime` are the attempt time, and `lastLoginTime` is set. |
| B2 | A licensed user's license is unassigned | State becomes `NO_LICENSE`. `updateTime` changes and `lastLoginTime` is kept. |
| B3 | That user then tries to sign in and is denied (HTTP 400, "You are not assigned an active license") | State becomes `NO_LICENSE_ATTEMPTED_LOGIN`. `lastLoginTime` advances to the attempt time, `updateTime` changes, and `createTime` does not. |
| B4 | A license is granted again to an existing record | `updateTime` changes. `createTime` is not reset; only deleting the record resets it. |
| B5 | A grant is sent for a license that is already assigned to the same pool | `updateTime` changes. Reported from a customer deployment. |
| B6 | Native auto-assign is on and a `NO_LICENSE` user signs in | The user receives the user store's default tier. |
| B7 | A user is moved to a pool that has no free seat | Believed to fail and leave the user on the old seat. Not tested; see assumption A1. |

Two consequences shape the design:

- **`lastLoginTime` records sign-in attempts, not only licensed sessions (B1, B3).** A revoked user who comes back counts as recently seen from the moment they are denied.
- **`updateTime` changes on writes that change nothing (B5).** It cannot serve as a clock.

The SDK documentation says `NO_LICENSE_ATTEMPTED_LOGIN` is used only for a user's first login attempt. B3 contradicts it. This spec follows the observed behavior and does not depend on the state itself.

## 4. Definitions

All evaluation is per **project and location**. The locations processed for a project are the distinct `location` values in its config entries, as in GC today. A user entitled in two locations holds two licenses, which is how Discovery Engine counts seats.

### 4.1 Staleness clock

One computation, used for both revoking and granting:

```
lastSeen(record) = lastLoginTime   if present
                 = createTime      otherwise

stale(record)    = staleness_threshold_days > 0
                   AND (lastSeen is absent
                        OR lastSeen < now - staleness_threshold_days)
```

- This is the computation `GCService.shouldRevoke` uses today. The two MUST stay identical.
- `now` is captured once per run.
- `updateTime` MUST NOT be used in any decision.

### 4.2 Entitlement

For location L, only config entries with `location == L` count.

| Mode | The user's target in L |
|---|---|
| Automatic | The highest-precedence `subscription_tier` among entries whose groups contain the user. |
| Direct-law | The last listed entry whose groups contain the user. |

Both rules match joiner. The **target key** is `(SKU, project number, L)` in automatic mode and `(subscription ID, project number, L)` in direct-law mode.

### 4.3 Billing account lookup and pools

Reconcile retains Joiner's Billing Account and Resource Hierarchy resolution pipeline:

1. **Billing Account license config lookup:** Once at startup, reconcile calls `GeminiClient.FetchLicenseConfigIndex(ctx, cfg.BillingAccountID, directLaw)` (Discovery Engine REST v1alpha `billingAccounts.billingAccountLicenseConfigs.list` on the global endpoint). This enumerates all `ACTIVE` `BillingAccountLicenseConfig` subscriptions under the billing account and parses each `LicenseConfigDistributions` entry (`projects/{projectNumber}/locations/{location}/licenseConfigs/{id}`) together with its allocated seat count.
2. **Project number resolution:** Once at startup, reconcile calls `ResourceManagerClient.ResolveProjectNumber(ctx, projectID)` (Cloud Resource Manager API v3 `projects.get`) for every project assigned to this task shard. Discovery Engine resource paths use numeric project numbers, while `entitlements.json` uses human-readable project IDs.
3. **Multi-pool preservation per key:** `LicenseConfigIndex` maps each `LicenseConfigKey` to an ordered **slice** (`[]LicenseConfigEntry`), never a single entry. When a billing account holds multiple `ACTIVE` subscriptions for the same `(SKU, ProjectNumber, Location)`, every pool is retained in the slice so grants and moves can spill across pools when one fills up (preserving Joiner's multi-pool fix).
4. **Indexing modes:**
   - Automatic mode keys by `(SKU, ProjectNumber, Location)`.
   - Direct-law mode keys by `(SubscriptionID, ProjectNumber, Location)`.
   - In both modes, each `LicenseConfigEntry` also records the subscription's `SKU` so reconcile can determine the held tier's SKU even in direct-law mode.

A **pool** is one `licenseConfig` resource (`LicenseConfigEntry`). Reconcile uses `LicenseConfigIndex` both to resolve outbound grant/move targets and to classify each existing `UserLicense.LicenseConfigPath` returned by `ListUserLicenses`:

| Term | Meaning for location L |
|---|---|
| Managed pools | All pools in `LicenseConfigIndex` belonging to any key configured in the project's entries for L. A license in a managed pool must be justified by group membership. |
| Unmanaged pools | Every other pool (including an unconfigured native auto-assign tier such as Standard, or any pool whose path cannot be parsed). |

- **Already correct:** the user holds an `ASSIGNED` license in **any** pool of their target key (so a user already seated in a key's second pool is never rewritten to the first pool).
- **Pool matching:** a license's `LicenseConfigPath` is matched to index entries on the `(location, licenseConfigID)` pair parsed from `projects/{project}/locations/{location}/licenseConfigs/{id}`, rather than full-string equality. A project ID in one path and a project number in the other then cannot cause a mismatch. A path that does not parse is treated as an unknown, unmanaged pool.
- **Downgrade:**
  - Automatic mode: a move where the target key's SKU has strictly lower precedence than the held pool's SKU.
  - Direct-law mode: a move where the target key's entry appears **earlier** in L's config than the held pool's entry (or, if the held pool is unmanaged, where the target SKU has strictly lower precedence than the held pool's SKU).
- **Upgrade:** every other move. This includes a move from a pool whose SKU is unknown, a move from an unmanaged lower tier to a managed tier, and a move between two subscriptions of the same SKU where the target has higher priority.

## 5. Configuration

### 5.1 Job settings

| Variable | Under `JOB_TYPE=reconcile` |
|---|---|
| `JOB_TYPE` | `reconcile` |
| `DRY_RUN` | Supported. See section 8.5. |
| `DIRECT_LAW` | Supported, with the entitlement rule in section 4.2. |
| `GC_GROUP_CACHING_MODE` | Ignored. Group lists are always cached. |
| `GC_SKIP_GROUP_EVAL` | Ignored. Reconcile always evaluates both staleness and group membership. (If set to a non-boolean value, `LoadJobSettings` still rejects the invalid syntax as today.) |
| `CLOUD_RUN_TASK_INDEX`, `CLOUD_RUN_TASK_COUNT` | Unchanged. Projects are sharded by the same deterministic partition. |

**Deployment & schedule**

- Deployed as one Cloud Run Job definition on one Cloud Scheduler trigger.
- **Recommended initial schedule:** every **6 hours**. Benchmarks for 45,000 users show Joiner completing in ~15–20 minutes and GC completing in ~3 hours; with Reconcile sharing the group cache and avoiding no-op rewrites, 6 hours is a safe starting interval that satisfies the PRD's <24-hour revocation requirement and can be tuned downward after benchmarking.
- **IAM & OAuth:** uses the exact IAM roles (`roles/discoveryengine.admin`, `roles/cloudidentity.groups.viewer`, `roles/secretmanager.secretAccessor`, `roles/billing.viewer`) and OAuth scopes (`cloud-platform`, `admin.directory.group.member.readonly`) already required by Joiner and GC.

### 5.2 `entitlements.json`

Reconcile runs directly from the existing `entitlements.json` schema with **no new fields and no changes to `internal/config/config.go`**.

**Native auto-assign constraint (until follow-up spec):** Because unmanaged pools are identified strictly by their absence from `entitlements.json` for a given project and location, the user store's native auto-assign default tier MUST NOT also be configured for groups in that same project and location. If an overlap is configured, reconcile treats the pool as managed and revokes non-members every run, while auto-assign attempts to hand the seat back on next sign-in (which fails if the pool is full). Explicit `fallback_subscription_tier` support to handle overlap safely is deferred to the follow-up spec.

## 6. Decision rules

### 6.1 Licenses in state `ASSIGNED`

Rows are evaluated in order. The first match decides.

| # | Condition | Action |
|---|---|---|
| 1 | The record is stale | Revoke (reason: stale). Applies to **every** pool (managed and unmanaged). |
| 2 | The user is in the cached membership for L and is already correct | None. No write. |
| 3 | The user is in the cached membership for L and the move is a downgrade | Queue for tier-aware `HasMember` confirmation (section 6.3), then apply confirmed downgrades in batches (section 8.2). |
| 4 | The user is in the cached membership for L, any other case | Queue for batched upgrade in place. |
| 5 | The user is not in the cache and the license is in a **managed** pool | Run priority-ordered `HasMember` check across L's entries (section 6.3): keep if confirmed at held tier, queue move if confirmed at another tier, or revoke if in none of L's groups (reason: unentitled). |
| 6 | The user is not in the cache and the license is in an **unmanaged** pool | None. |

Rows 3 and 4 also apply when an entitled user holds an unmanaged license (such as a native auto-assigned fallback license): they are moved to their entitled tier, as joiner does today.

Records in any other state (`REVOKED` / `NO_LICENSE` / `NO_LICENSE_ATTEMPTED_LOGIN`) are never written by the revoke phase.

### 6.2 Entitled users with no `ASSIGNED` license in L

| # | Condition | Action |
|---|---|---|
| 1 | The user's license was revoked earlier in this run | None. |
| 2 | No license record exists | Queue for batched grant. |
| 3 | A record exists and is not stale | Queue for batched grant. |
| 4 | A record exists and is stale | Hold back, and count it. |

- Row 3 covers users who were denied at sign-in (B1, B3), users whose license was removed by mistake, and users who left a group and came back while still active.
- Row 4 prevents the revoke and re-grant loop. A stale user gets a license again only after they try to sign in.
- With `staleness_threshold_days = 0` nothing is ever stale, so every entitled user without a license is granted, as joiner does today.

### 6.3 Membership checks (tier-aware `HasMember` fallback)

**Cache.** Each distinct group (normalized by trimmed lowercase email) is listed once per run via `ListMembers` (`includeDerivedMembership=true`) and shared across all projects and locations. Only `USER` members are kept. Lookups use normalized addresses (section 8.4).

Reconcile's `HasMember` fallback is strictly more capable than GC's baseline check (which only asks *"is this user in any group?"* and leaves the license untouched on any hit):

**1. Before revoking a cache-miss user on a managed pool (6.1 row 5):**
- Iterate L's configured entries in **priority order** (descending SKU precedence in automatic mode; reverse config order in direct-law mode), calling `HasMember(ctx, groupEmail, license.UserEmail)` for each entry's groups and stopping on the first `true`:
  - **Hit matches the user's held key:** keep the license unchanged (`licenses_unchanged`).
  - **Hit is a different key:** the user left their held tier's groups (or was missed by the cache due to alias or `MaxPagesPerGroup` truncation) and is actually entitled to that lower/other tier. Queue an already-confirmed **downgrade** or **upgrade** to that key instead of leaving them stuck on their old tier.
  - **All `false`:** revoke as unentitled.
- This runs **only** on cache misses (row 5), so it is mutually exclusive with rows 2–4 and never conflicts with cached upgrades or downgrades.

**2. Before applying a cached downgrade (6.1 row 3):**
- A cache miss in a higher-tier group (alias or `MaxPagesPerGroup` truncation) must not over-downgrade a user.
- Iterate L's configured entries whose priority sits **strictly above the cached target and up to and including the held tier**, in **priority order** (descending SKU precedence in automatic mode; reverse config order in direct-law mode), calling `HasMember` and stopping on the first `true`:
  - **Hit matches the held key:** cancel the downgrade (`licenses_unchanged`).
  - **Hit is an intermediate key:** enforce normal tiering precedence by **retargeting the downgrade to that next-highest qualified tier** instead of downgrading all the way to the cached target.
  - **All `false`:** confirm the downgrade to the cached target.
- If no configured entry in L has higher priority than the cached target up to the held tier (for example, downgrading from an unmanaged higher tier), no `HasMember` call is needed and the downgrade proceeds.

**Invalid member key.** If any `HasMember` call returns `ErrInvalidMemberKey`, skip the user immediately: no revoke, no move, and emit one `WARN` with `problematic_username` (the sole permitted PII exception, matching GC).

**Tier without a pool.** Either check above can land on a configured key that has no pool in `LicenseConfigIndex`. This is possible when no cached user targets that key, so the check in section 8.2 step 1 did not cover it. In that case:
- leave the user's current license unchanged: no revoke, no move;
- count it in `licenses_unchanged` and keep running;
- log one `WARN` per key per location, with message `"configured tier has no license pool; leaving matching licenses unchanged"` and fields `project_id`, `location`, `subscription_tier`, `subscription_id` (empty in automatic mode). This `WARN` carries no user address.

`HasMember` is always called with the principal stored on the license record.

GC's own `HasMember` logic in `gc.go` MUST NOT change.

## 7. Worked scenarios

| Scenario | What reconcile does |
|---|---|
| A group member stops signing in | After the threshold, revokes the license as stale and does not grant it again. When the user tries to sign in and is denied, `lastLoginTime` advances, and the next run grants. |
| The same, with native auto-assign on | Revokes as stale. The user gets the fallback tier at their next sign-in, and the next run moves them up to their entitled tier. |
| A member leaves every group for a managed tier | After priority-ordered `HasMember` confirms they are in none of L's groups, revokes as unentitled. With auto-assign on, the user gets the fallback tier at their next sign-in. |
| A member moves from tier A (rank 13) to tier C (rank 9), while still in tier B (rank 12) which missed the cache | `HasMember` checks rank 13 (`false`), then rank 12 (`true`), and downgrades the user to rank 12 instead of rank 9. |
| A cache-miss (alias or truncated group) user on rank 13 leaves rank 13's group but stays in rank 9's group | Row 5 checks rank 13 (`false`), then rank 9 (`true`), and queues a downgrade to rank 9 instead of keeping rank 13. |
| A license is removed by mistake from an active member | Grants it back on the next run. |
| A new member who has never signed in | Grants. The user has `staleness_threshold_days` from record creation to sign in. After that the license is revoked as stale and held back until their first attempt. |
| A non-member holds an unconfigured auto-assigned fallback license | Leaves it alone during membership checks; revokes it only if it goes stale. |
| A cache-miss user is found through `HasMember` in a configured tier that has no pool | Leaves the license unchanged and logs one `WARN` for that tier and location. |

## 8. Algorithm

### 8.1 Once per run

1. Call `FetchLicenseConfigIndex(ctx, cfg.BillingAccountID, directLaw)` to load all active billing account license configs and their multi-pool distributions.
2. Call `ResolveProjectNumber(ctx, projectID)` for each project in this task's shard.
3. Capture `now`.

Group member lists are fetched via `ListMembers` on first use and cached by normalized group email for the rest of the run.

### 8.2 Per project

**Before any license is read or written for the project:**

1. **Resolve and check targets for every location.** For each distinct location L configured in the project, build L's entitlement map (`normalizedEmail → target`) from the group cache. Every target key that at least one cached user maps to, in any of the project's locations, MUST resolve to at least one pool in `LicenseConfigIndex`. Otherwise fail the project with nothing read or written, using the same error Joiner returns. Earlier projects in the run keep their writes.

**Then, for each location L in config order,** run the steps below in this order. The order is mandatory so seats are freed before higher tiers or new joiners claim them.

2. **Scan and revoke.** Page through `ListUserLicenses` for L and classify each record with section 6.1:
   - Flush revocations (`LicenseActionRevoke`) in chunks of up to `MaxBatchSize` at the end of each page.
   - Queue cached downgrades (unconfirmed), Row-5 confirmed moves, and cached upgrades.
   - For each entitled user, record whether a `UserLicense` exists, its stored `UserPrincipal`, and whether it is stale.
3. **Downgrades (confirm, then apply in batches).**
   - First, run the tier-aware `HasMember` confirmation loop (section 6.3) across all unconfirmed downgrade candidates, producing the final list of confirmed (and retargeted) downgrades. If a retargeted key has no pool, leave that license unchanged (section 6.3, "Tier without a pool").
   - Combine with any already-confirmed downgrades from step 2 (Row 5), group by target key, and apply in **batches of up to `MaxBatchSize` (100)** via `BatchUpdateUserLicenses`.
4. **Upgrades (batched).** Group all queued upgrades by target key and apply in **batches of up to `MaxBatchSize` (100)**.
5. **New grants (batched).** Evaluate entitled users who had no `ASSIGNED` license in L (section 6.2), group eligible grants by target key, and apply in **batches of up to `MaxBatchSize` (100)**.

Downgrades and upgrades remain separate sequential phases (rather than one mixed batch) so seats vacated by downgrades are free before upgrades request them, while every write phase batches up to `MaxBatchSize` updates per API call to minimize RPC overhead.

License pages are not accumulated across pages. Memory is bounded by one location's entitlement map, the shared group cache, and the queued moves.

### 8.3 Writes

- **Revokes** are `LicenseActionRevoke` updates with the stored principal, in chunks of at most `MaxBatchSize` (100). Grants and revokes are never mixed in one call (revokes omit `license_config` from the field mask).
- **Moves and grants** are `LicenseActionGrant` updates carrying the target pool's path. Within each phase, updates are grouped by target key, sorted by normalized address within each key for determinism, and sent pool by pool in `LicenseConfigIndex` slice order.
- **Exhaustion** uses the same multi-pool spill and 1-by-1 fallback logic as Joiner: on `ErrLicensesExhausted`, call `FetchLicenseUsageStats` for observability, retry remaining users in the chunk 1-by-1 until exhaustion, carry unseated users to the key's next pool, and soft-fail whoever remains after the last pool.
- **Full pool skipped for the rest of the key:** once the 1-by-1 fallback confirms a pool is full, the rest of that key's users (the remainder of the current chunk and every later chunk) go straight to the key's next pool instead of retrying the full pool chunk by chunk, as Joiner does. This is safe because no user in a reconcile batch already holds a seat of that key (already-correct users are excluded), so no further write to the full pool could succeed.
- A soft-failed move leaves the user on their current seat (assumption A1) and is retried on the next run.
- **No-op rule:** reconcile MUST NOT send a write for a license that is already correct. A second run with no change in groups, licenses, or sign-ins issues zero write calls (apart from retrying users who were soft-failed).

### 8.4 Email handling

- **Matching** between group members and license records uses the normalized address (`strings.ToLower(strings.TrimSpace(email))`).
- **Existing records** are written with the `UserPrincipal` exactly as stored on the record (the API marks it immutable).
- **New records** are created with the address exactly as Cloud Identity returned it, matching Joiner.

### 8.5 Dry run

When `DRY_RUN=true`, all read calls (`FetchLicenseConfigIndex`, `ResolveProjectNumber`, `ListMembers`, `ListUserLicenses`, and `HasMember` confirmations) run in full, and zero write calls (`BatchUpdateUserLicenses`) are made. Counts reflect the planned actions; pool exhaustion is not simulated.

## 9. Error handling and transient retry

### 9.1 Service-layer error classification

| Condition | Class | Behavior |
|---|---|---|
| `ErrLicensesExhausted` on a grant or move | Soft | Section 8.3 (usage stats, 1-by-1 retry, spill across pools). Counted in `licenses_soft_failed`. Exit 0. |
| `ErrInvalidMemberKey` from `HasMember` | Soft | Skip the user (no revoke, no move). `WARN` with `problematic_username`. |
| `HasMember` lands on a configured tier with no pool | Soft | Leave the license unchanged, count it in `licenses_unchanged`, and `WARN` once per key per location (section 6.3). |
| A target key with cached users has no pool, in any of the project's locations | Hard | Fail the project before any license read or write (section 8.2 step 1). |
| Group listing reaches `MaxPagesPerGroup` | Soft | `WARN` and continue with partial list. `HasMember` checks protect revocations and downgrades. |
| License listing reaches `MaxPagesPerGroup` | Soft | `WARN`. Revocations and moves from pages read stand. New grants are skipped for that location because "no record" cannot be distinguished from "not listed". |
| `ErrAPIRateLimited` / `ErrAPIUnavailable` (after adapter retries exhausted) | Hard | Return error. Run stops and job exits 1. |
| All other errors | Hard | Return error. Run stops and job exits 1. |

A hard failure can leave a project with revocations applied and grants pending. The next run completes it because every step is idempotent.

### 9.2 Adapter-level exponential backoff & retry (429 / 5xx)

For large enterprise runs (45,000–150,000+ users), transient rate-limit and server errors MUST be retried automatically in the adapter layer rather than aborting the job immediately.

1. **Zero external dependencies (`go.mod` unchanged):** Implement a reusable package at `internal/adapters/retry` using only the Go standard library (`context`, `errors`, `log/slog`, `math/rand/v2`, `time`) plus `internal/middleware` and `internal/models`. Keeping retry inside `internal/adapters/retry` preserves strict Hexagonal Architecture (ports and services stay transport-agnostic).
2. **Retryable vs. non-retryable classification:**
   - **Retryable (`retry.IsRetryable`):** `errors.Is(err, models.ErrAPIRateLimited)` or `errors.Is(err, models.ErrAPIUnavailable)`.
   - **Non-retryable (immediate return, zero retries):** `ErrInvalidMemberKey` (HTTP 400), `ErrLicensesExhausted` (gRPC `InvalidArgument` subscription limit), `ErrAPIUnauthorized` (HTTP 401 / non-quota 403, gRPC `Unauthenticated`/`PermissionDenied`), `ErrAPINotFound` (HTTP 404, gRPC `NotFound`), context cancellation (`context.Canceled`, `context.DeadlineExceeded`), and any other error.
3. **Cloud Identity HTTP 403 rate-limit nuance:** Update `mapHTTPError` in `internal/adapters/cloudidentity/adapter.go` so HTTP `403` responses containing a `googleapi.ErrorItem` whose `Reason` is `"rateLimitExceeded"`, `"userRateLimitExceeded"`, or `"quotaExceeded"` map to `models.ErrAPIRateLimited` (and are retried). All other HTTP `403` errors continue to map to `models.ErrAPIUnauthorized` (not retried).
4. **Backoff parameters and cancellation:**
   - `retry.DefaultConfig()` (production): `MaxRetries: 4` (1 initial + up to 4 retries = 5 total attempts), `BaseDelay: 1s` (`1s, 2s, 4s, 8s`), `MaxDelay: 30s`, `Jitter: true` (uniform randomization in `[0.5*delay, 1.0*delay]` to avoid thundering herds across sharded tasks).
   - `retry.TestConfig()` (unit tests): `MaxRetries: 4`, `BaseDelay: 0`, `MaxDelay: 0`, `Jitter: false` — wired into package-private test constructors (`cloudidentity.newWithMembers`, `discoveryengine.newWithClient`, `discoveryengine.newWithFactory`) so unit tests run with `0ms` sleep.
   - `retry.Do` checks `ctx.Err()` before each attempt and selects on `ctx.Done()` during backoff timers, aborting immediately on cancellation.
   - Each retry logs at `WARN` via `middleware.LoggerFromContext(ctx).WarnContext` with structured fields: `operation`, `attempt`, `max_retries`, `backoff_ms`, `error` (no user email addresses).
5. **Wrapped adapter methods:**
   - `cloudidentity.Adapter.ListMembers` (`"cloudidentity.ListMembers"`)
   - `cloudidentity.Adapter.HasMember` (`"cloudidentity.HasMember"`)
   - `discoveryengine.Adapter.ListUserLicenses` (`"discoveryengine.ListUserLicenses"`, resetting `protos = nil` each attempt and treating `iterator.Done` as `nil`)
   - `discoveryengine.Adapter.BatchUpdateUserLicenses` (`"discoveryengine.BatchUpdateUserLicenses"`)
   - *Note:* Low-volume REST calls (`FetchLicenseConfigIndex`, `FetchLicenseUsageStats`, `resourcemanager.ResolveProjectNumber`) do not currently have mock constructors and are not wrapped in this phase; they can be added later with the same `retry.Do` helper if needed.

## 10. Coexistence with the legacy jobs

If an admin deploys reconcile and forgets to disable `joiner` and `garbage_collection` on the same project, the result MUST be no worse than the legacy pair alone.

| Interaction | What happens | Compared with the legacy pair |
|---|---|---|
| Joiner re-grants stale users reconcile holds back | Revoke and re-grant loop | Same |
| Joiner's rewrites | `updateTime` churn. No effect on reconcile's decisions. | Same |
| Joiner re-stamps users onto a key's first pool | Reconcile accepts any pool of the key | No conflict |
| GC's staleness check | Same clock, so both pick the same users. Whichever runs first revokes. | No conflict |
| GC's membership check with group evaluation on | Revokes non-member unmanaged users that reconcile leaves alone | Same as GC alone |
| Reconcile's per-location grants and revokes | Joiner and GC do not undo them | No conflict |

The mistake costs reconcile's improvements while it lasts. It does not cost correctness.

To keep this true, reconcile MUST:

1. Use the same staleness clock as GC (section 4.1).
2. Resolve direct-law entitlements as joiner does (section 4.2).
3. Create new records with the address form joiner uses, and match existing records case-insensitively (section 8.4).
4. Require no changes to `entitlements.json` (section 5.2).

## 11. Observability

Inherited from the legacy jobs:

- Structured JSON through `log/slog`, using `middleware.LoggerFromContext(ctx)`.
- `workflow` (here `reconcile`) and `task_index` on every line.
- No user email address at `INFO` or above, except `problematic_username` on `ErrInvalidMemberKey`.

### Log messages and field compatibility

Message names mirror Joiner's conventions with `"reconcile"` in place of `"joiner"`, and preserve Joiner's and GC's existing metric field names (including Joiner's per-project, per-tier `licenses_granted_<tier>` breakdown) so customer log-based metrics and dashboards carry over cleanly:

| Event | Level | Message | Fields |
|---|---|---|---|
| Workflow start | `INFO` | `"reconcile workflow starting"` | `project_count`, `staleness_threshold_days`, `dry_run`, `direct_law_mode` |
| Per-project summary | `INFO` | `"project processed"` | `project_id`, `licenses_granted`, `licenses_granted_<tier>` (for each tier with grants/moves, matching Joiner's `strings.ToLower(strings.TrimPrefix(sku, "SUBSCRIPTION_TIER_"))`), `licenses_soft_failed`, `groups_processed`, `licenses_revoked`, `licenses_revoked_stale`, `licenses_revoked_unentitled`, `licenses_regranted_while_stale`, `users_evaluated`, `licenses_downgraded`, `licenses_upgraded`, `licenses_held_back_stale`, `licenses_unchanged`, `dry_run`, `direct_law_mode` |
| External modification detected | `WARN` | `"Another system or admin is editing license assignments; therefore, Reconcile's system behavior may deviate from documentation or expectations"` | `project_id`, `licenses_regranted_while_stale` (emitted once per project when `licenses_regranted_while_stale > 0`) |
| Tier without a pool | `WARN` | `"configured tier has no license pool; leaving matching licenses unchanged"` | `project_id`, `location`, `subscription_tier`, `subscription_id` (once per key per location; section 6.3) |
| Workflow failure | `ERROR` | `"reconcile workflow failed"` | `project_id`, `error`, `licenses_granted_before_failure`, `licenses_revoked_before_failure`, `groups_processed_before_failure`, `users_evaluated_before_failure` |
| Workflow complete | `INFO` | `"reconcile workflow complete"` | `duration_ms`, `licenses_granted`, `licenses_soft_failed`, `groups_processed`, `licenses_revoked`, `licenses_revoked_stale`, `licenses_revoked_unentitled`, `licenses_regranted_while_stale`, `users_evaluated`, `licenses_downgraded`, `licenses_upgraded`, `licenses_held_back_stale`, `licenses_unchanged`, `dry_run`, `direct_law_mode` |
| Batch & exhaustion logs | `DEBUG` / `WARN` | Same messages and fields as Joiner and GC (`"batch granted"`, `"batch revoked"`, `"license pool nearing exhaustion, initiating 1-by-1 fallback"`, `"1-by-1 fallback hit hard limit; pool is completely exhausted"`, `"1-by-1 fallback complete, soft-failing remaining users"`, `"batch granted 1-by-1 after pool exhaustion"`) | Preserved verbatim |
| Adapter retry | `WARN` | `"transient API error, retrying with exponential backoff"` | `operation`, `attempt`, `max_retries`, `backoff_ms`, `error` |

Notes on count definitions:
- `licenses_revoked` = `licenses_revoked_stale` + `licenses_revoked_unentitled` (preserves GC's aggregate field).
- `licenses_granted` counts new grants (step 5); `licenses_downgraded` and `licenses_upgraded` count tier moves (steps 3 and 4). Per-tier `licenses_granted_<tier>` counts all `LicenseActionGrant` successes (new grants + moves) targeting `<tier>`, matching Joiner's grant-by-tier tracking. A project's `licenses_granted_<tier>` fields therefore add up to `licenses_granted` + `licenses_downgraded` + `licenses_upgraded`.
- `licenses_unchanged` counts `ASSIGNED` licenses left as they are: already correct (row 2), cache-miss users confirmed on their held tier (row 5), non-members on unmanaged pools (row 6), cancelled downgrades, and users whose `HasMember` tier has no pool (section 6.3).
- **External modification warning (`licenses_regranted_while_stale`):** During step 2 (scan and revoke), for each `ASSIGNED` license revoked as stale (6.1 row 1), if `lastSeen` is non-zero, `UpdateTime` is non-zero, and `UpdateTime.After(lastSeen.AddDate(0, 0, staleness_threshold_days))`, increment `licenses_regranted_while_stale`. Because reconcile never writes to a stale user's license, a write after the user became stale indicates an external actor (e.g., a forgotten legacy `joiner` job, an admin editing manually, or another cron script). When `licenses_regranted_while_stale > 0` for a project, emit the `WARN` above once per project. This is the sole use of `UpdateTime`; it is never used in any license decision.

## 12. Code changes

Strict Hexagonal Architecture applies: `ReconcileService` imports `internal/ports` only, never adapter or SDK packages.

**Decoupling requirement:** `reconcile.go` MUST NOT call any function or depend on any type defined in `joiner.go` or `gc.go`, and `reconcile_test.go` MUST NOT depend on any helper defined in `joiner_test.go` or `gc_test.go`. If `joiner.go`, `gc.go`, `joiner_test.go`, and `gc_test.go` are deleted in the future, reconcile and its tests MUST still compile and pass with zero edits. Any genuinely shared pure helpers (such as chunking, email normalization, or staleness evaluation) either live in a standalone `internal/services/helpers.go` (not inside `joiner.go` or `gc.go`) or are defined privately inside `reconcile.go`.

| File | Change |
|---|---|
| `internal/adapters/retry/retry.go` | **New.** Stdlib-only exponential backoff + jitter helper (section 9.2). |
| `internal/adapters/cloudidentity/adapter.go` | Add `retryCfg`; wrap `ListMembers` and `HasMember` in `retry.Do`; map HTTP 403 rate-limit/quota reasons to `ErrAPIRateLimited`. |
| `internal/adapters/discoveryengine/adapter.go` | Add `retryCfg`; wrap `ListUserLicenses` and `BatchUpdateUserLicenses` in `retry.Do`; populate `LicenseConfigEntry.SKU` in both automatic and direct-law modes; map `p.UpdateTime` onto `UserLicense.UpdateTime` (for external-modification warning observability only). State mapping unchanged. |
| `internal/models/enums.go` | Add `WorkflowReconcile = "reconcile"`. |
| `internal/models/types.go` | Add `SKU` to `LicenseConfigEntry`; add `UpdateTime time.Time` to `UserLicense`. |
| `internal/models/dto/sync.go` | Add `SyncReconcileRequest` and `SyncReconcileResponse`. |
| `internal/config/job_settings.go` | Accept `reconcile` as a valid `JOB_TYPE`. |
| `internal/services/reconcile.go` | **New.** `ReconcileService` holding `IdpClient`, `GeminiClient`, and `ResourceManagerClient`, completely independent of `joiner.go` and `gc.go`. |
| `cmd/job/main.go` | Dispatch `WorkflowReconcile` in step 7. |

No changes are required in:
- `internal/config/config.go` (`entitlements.json` schema is unchanged in this spec);
- `internal/ports/*` (so `internal/services/mocks_test.go` needs no new methods);
- `go.mod` / `go.sum` (zero new external dependencies);
- `internal/services/joiner.go` or `internal/services/gc.go` (left untouched unless extracting shared helpers into `internal/services/helpers.go` without altering any legacy signatures or behavior).

## 13. Tests

All tests are unit tests under the repo conventions:

- white-box, in the package under test;
- table-driven with `t.Run`;
- port mocks from `internal/services/mocks_test.go`;
- adapter tests through package-private `newWith*` constructors using `retry.TestConfig()` (`0ms` sleep);
- no credentials and no network.

`go test -v ./...`, `go vet ./...`, and `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /tmp/job ./cmd/job` MUST pass.

### 13.1 Existing tests and deletion safety

- Every existing test MUST pass without edits.
- Two existing tests call unexported functions directly: `TestJoinerService_collectGroupMembers_PageLimitReached` (`collectGroupMembers`, `userEntitlement`) and `TestGCService_processProject_PageLimitReached` (`GCService.processProject`). Do not alter those signatures.
- `reconcile_test.go` shares only `internal/services/mocks_test.go` with the legacy tests. Its own helpers (such as config/index builders and pointer helpers) MUST be defined in `reconcile_test.go` with distinct names (or in a separate `helpers_test.go`) so deleting `joiner_test.go` and `gc_test.go` later does not break `reconcile_test.go`.

### 13.2 New file: `internal/adapters/retry/retry_test.go`

1. Immediate success on first attempt (`fn` called once).
2. Transient `ErrAPIUnavailable` on attempts 1 and 2, then `nil` on attempt 3 (`fn` called 3 times, returns `nil`).
3. Transient `ErrAPIRateLimited` exhausted across all `1 + MaxRetries` attempts (`fn` called `1 + MaxRetries` times, returns `ErrAPIRateLimited`).
4. Non-retryable errors (`ErrInvalidMemberKey`, `ErrLicensesExhausted`, `ErrAPIUnauthorized`, `ErrAPINotFound`) fail on attempt 1 with zero retries (`fn` called once).
5. Context cancelled during backoff wait aborts immediately without running remaining attempts.
6. `computeDelay` verifies exponential doubling, `MaxDelay` capping, and `Jitter` bounds `[0.5*delay, 1.0*delay]`.
7. `IsRetryable` returns `false` for `nil`, `context.Canceled`, and a wrapped `context.DeadlineExceeded`, and `true` for a wrapped `ErrAPIRateLimited` or `ErrAPIUnavailable`.
8. `DefaultConfig` returns `MaxRetries: 4`, `BaseDelay: 1s`, `MaxDelay: 30s`, `Jitter: true`.

### 13.3 Additions to existing test files

| File | Add |
|---|---|
| `internal/adapters/cloudidentity/adapter_test.go` | `TestListMembers_Transient503_RecoversOnRetry`; `TestHasMember_Transient503_RecoversOnRetry`; `TestHasMember_403RateLimitExceeded_MappedAndRetried` (and `userRateLimitExceeded`/`quotaExceeded`); `TestHasMember_InvalidMemberKey400_NotRetried` (verifies `Do` called once). |
| `internal/adapters/discoveryengine/adapter_test.go` | `TestListUserLicenses_TransientUnavailable_RecoversOnRetry`; `TestBatchUpdateUserLicenses_TransientResourceExhausted_RecoversOnRetry`; `TestBatchUpdateUserLicenses_LicensesExhausted_NotRetried` (verifies `BatchUpdateUserLicenses` called once); `LicenseConfigEntry.SKU` assertions in `TestAccumulateLicenseConfigs_*` (automatic and direct-law); `NO_LICENSE_ATTEMPTED_LOGIN` record mapped as non-assigned with `lastLoginTime` and `createTime` populated; `update_time` mapped when present and zero when nil. |
| `internal/config/job_settings_test.go` | `JOB_TYPE=reconcile` happy-path case, plus a case confirming `GC_SKIP_GROUP_EVAL=true` and `GC_GROUP_CACHING_MODE=true` are accepted under `JOB_TYPE=reconcile`. |
| `internal/models/enums_test.go` | `WorkflowReconcile` in `TestWorkflowType_Values`. |
| `internal/models/dto/sync_test.go` | `Validate`, request-ID, and zero-value tests for `SyncReconcileRequest` and `SyncReconcileResponse`. |

No test changes are needed in `internal/config/config_test.go`, `internal/services/mocks_test.go`, or `internal/middleware/logging_test.go`. `cmd/job/main.go` has no tests today.

### 13.4 New file: `internal/services/reconcile_test.go`

Cases that assert on log output capture logs by replacing `slog.Default()` for the test and restoring it in `t.Cleanup`. These cases MUST NOT run in parallel.

**Staleness and grants** (sections 4.1 and 6.2)

1. A stale assigned license is revoked whether its pool is managed or unmanaged, and the user is not granted in the same run.
2. An entitled user with no assigned license:
   - is held back when their record is stale;
   - is granted with the stored `UserPrincipal` when their record is not stale;
   - is granted with the address as Cloud Identity returned it when no record exists.
3. With `staleness_threshold_days = 0`, nothing is revoked as stale and every entitled user without a license is granted.
4. The staleness clock agrees with GC across all cases: recent sign-in, old sign-in, and no sign-in with recent, old, and absent `createTime`.

**No-op rule and matching** (sections 4.3, 8.3, and 8.4)

5. An already-correct license produces no write, including one in a key's second pool. A second run issues no writes.
6. Matching ignores case and surrounding whitespace.
7. A held pool matches its index entry when the two paths differ only in project ID versus project number. An unparseable path is treated as unmanaged.

**Membership & tier-aware `HasMember` fallback** (sections 6.1 and 6.3)

8. Cache-miss non-member on a managed pool: priority-ordered `HasMember` returns `false` for all of L's groups → revoked; returns `true` for the held tier → kept unchanged; returns `ErrInvalidMemberKey` → skipped with a `WARN` (`problematic_username`).
9. Cache-miss user on a managed higher tier where `HasMember` is `false` for the held tier and `true` for a lower tier in L → queued for downgrade to that lower tier (not kept on the higher tier, not revoked).
10. Non-member on an unmanaged pool (e.g. unconfigured native auto-assign tier) is left alone.
11. Entitled user on an unmanaged pool is moved up to their entitled tier.
12. Members whose type is not `USER` are ignored.
13. A group shared across several projects and locations is listed once per run.
14. Multi-page group and license listings are read in full.

**Moves & batching** (sections 6.1, 6.3, 8.2, and 8.3)

15. Cached downgrade with O1 multi-tier confirmation (automatic mode):
    - `HasMember` `true` on held tier → downgrade cancelled;
    - `HasMember` `false` on held tier, `true` on an intermediate tier → downgraded to the intermediate tier (next highest qualified SKU);
    - `HasMember` `false` on all tiers above cached target → downgraded to cached target;
    - `ErrInvalidMemberKey` → skipped with `WARN`.
16. Downgrade from an unmanaged higher tier (no configured groups for held tier) proceeds without unnecessary `HasMember` checks.
17. Multiple confirmed downgrades to the same target key are applied together in a single `BatchUpdateUserLicenses` batch (up to `MaxBatchSize`), not 1-by-1; same for upgrades and new grants.
18. Writes within a location are ordered: revokes → downgrades → upgrades → grants.
19. Direct-law mode: last listed entry wins, already-correct checks subscription ID, and downgrade confirmation checks higher-priority (later-listed) entries in reverse order.
20. More than `MaxBatchSize` revocations and more than `MaxBatchSize` grants are chunked; grants and revokes never share a call.
21. Exhaustion & multi-pool spill: both a grant and an upgrade into a full pool call `FetchLicenseUsageStats`, retry 1-by-1, spill to the key's next pool in the slice, and soft-fail remaining users after the last pool (no revoke sent for a soft-failed upgrade).
22. Updates within a target key are sent in deterministic order across runs.

**Locations** (section 4)

23. A user entitled in two locations is granted in both. A license in L is not justified by a group that appears only in another location's entries.

**Errors and limits** (section 9)

24. A license listing reaching `MaxPagesPerGroup` logs a `WARN`, applies revocations/moves from pages read, and skips new grants for that location. A group listing reaching `MaxPagesPerGroup` logs a `WARN` and continues.
25. A target key with no pool in `LicenseConfigIndex` fails the project before any license read or write, including when the key belongs to a later location of the project.
26. Hard errors from each port (`FetchLicenseConfigIndex`, `ResolveProjectNumber`, `ListMembers`, `ListUserLicenses`, `HasMember`, `BatchUpdateUserLicenses`, `FetchLicenseUsageStats`) propagate and halt further writes.
27. A cancelled context returns an error before any port call.

**Dry run and reporting** (sections 8.5 and 11)

28. In dry run, `BatchUpdateUserLicenses` is never called and all counts reflect planned actions.
29. A run exercising every action reports accurate counts in the response and logs, including Joiner-compatible `licenses_granted_<tier>` fields on `"project processed"`, `"reconcile workflow complete"`, and `licenses_revoked` = `licenses_revoked_stale + licenses_revoked_unentitled`.
30. Log output at `INFO` and above contains no user email address except `problematic_username`.
31. External modification warning: a stale `ASSIGNED` license whose `UpdateTime` is later than `lastSeen + staleness_threshold_days` increments `licenses_regranted_while_stale` and emits the exact `WARN` message (`"Another system or admin is editing license assignments; therefore, Reconcile's system behavior may deviate from documentation or expectations"`) once per project; a stale license with zero `UpdateTime`, zero `lastSeen`, or `UpdateTime <= lastSeen + staleness_threshold_days` does not increment the count or emit the warning.

**Added in rev 4**

32. A `HasMember` hit on a configured tier with no pool, from row 5 and from a retargeted downgrade, leaves the license unchanged: no write, counted in `licenses_unchanged`, and the run continues. Two users hitting the same tier in one location produce exactly one tier-without-pool `WARN`, and that `WARN` contains no user address.
33. Two target keys written in the same phase are sent in a deterministic key order, the same on every run.
34. Direct-law downgrade from an unmanaged pool: the check covers entries listed after the cached target whose SKU is not above the held SKU. A hit retargets to that entry; no hit confirms the cached target.
35. A parseable license path that is not in `LicenseConfigIndex` is treated as unmanaged: a non-member is left alone, and an entitled member is moved to their target tier.
36. In direct-law mode, a configured subscription with no pool fails with the direct-law error text, which includes the subscription ID.
37. Once a pool is confirmed full, later chunks for that key go straight to the key's next pool: the full pool receives no further writes and `FetchLicenseUsageStats` is called once for it.

## 14. Behavior changes from the legacy jobs

| Area | Legacy | Reconcile |
|---|---|---|
| Stale user in an entitled group | GC revokes, joiner re-grants | Revoked once. Granted again only after a sign-in attempt. |
| License already correct | Joiner rewrites it every run | No write |
| User entitled in two locations of one project | Joiner grants one license (best tier across locations) | One license per entitled location |
| Groups that justify a license in location L | GC: any group in the project | Only groups in L's entries |
| Non-member on an unconfigured tier | GC revokes unless `GC_SKIP_GROUP_EVAL=true` | Left alone during membership checks; staleness still applies |
| Cache-miss user who moved to a lower tier | GC keeps old tier (`HasMember` true in lower group) | Priority-ordered `HasMember` moves user to the lower tier |
| Downgrade | Joiner applies whatever group lists say | Confirmed with multi-tier `HasMember` first (downgrades to next highest qualified tier) |
| Seats freed by revocation | Available at joiner's next run | Available in the same run (revokes → downgrades → upgrades → grants) |
| Group listing | Per project in joiner, optional cache in GC | Once per run, shared |
| Transient `429` / `5xx` errors | Immediate hard failure | Exponential backoff + jitter in adapter layer (benefits all three job types) |
| Self-healing (PRD FR-05) | Any group member without a license is granted | The same, unless the member's record is stale |

## 15. Assumptions and known limitations

**Assumptions**

- **A1.** Moving a user to a full pool fails with `ErrLicensesExhausted` and leaves them on their current seat. Not tested (deferred); Joiner already relies on it.
- **A2.** A grant that names a different pool moves an assigned user in place. Joiner already relies on it.
- **A3.** The behavior in section 3 is stable. It contradicts the SDK documentation in one place, so it could change. If a denied sign-in stopped advancing `lastLoginTime`, returning users would stay held back and `licenses_held_back_stale` would keep growing.

**Known limitations**

- **L1. Aliases.** A license stored under an alias of a group member's address is not matched to that member. Reconcile keeps or re-tiers it via `HasMember`, and may still grant the member's primary address a separate license. The legacy jobs behave the same.
- **L2. Manual assignment to a stale user** is revoked on the next run unless the user signs in first. GC behaves the same.
- **L3. Manual removal from an entitled, recently active user** is undone on the next run. Remove the user from the group instead. Joiner behaves the same.
- **L4. Native auto-assign overlap.** Until the follow-up fallback-tier spec is implemented, configuring the native auto-assign default tier for groups in the same project and location causes non-members on that tier to be revoked each run (section 5.2).
- **L5. Full pools.** If every pool involved is full, mutually dependent moves can soft-fail and are retried on the next run.
- **L6. Active sessions.** What happens to a session that is active when its license is revoked has not been tested.
- **L7. Forgotten legacy jobs.** While the legacy joiner also runs against a project, the loop and rewrites return (section 10).

## 16. Status of open items and follow-up work

All open items from rev 1 and rev 2 (O1–O8) are settled and incorporated into this specification.

### Rev 4 changes (from the implementation review)

- **Section 8.2:** targets for all of a project's locations are resolved and checked before any license is read or written for the project. Rev 3 checked each location just before its own writes.
- **Sections 6.3 and 9.1:** a `HasMember` hit on a configured tier with no pool leaves the license unchanged and logs a `WARN`. Rev 3 failed the run.
- **Section 8.3:** documented that a pool confirmed full is skipped for the rest of the key's users. This is intended behavior, not a defect.
- **Section 11:** defined `licenses_unchanged`, stated how the per-tier fields add up, and added the tier-without-pool `WARN`.
- **Section 13:** added tests 13.2 #7–8 and 13.4 #32–37, and tightened 13.4 #25.

### Follow-up spec (deferred)

- **[RECONCILE_FALLBACK_SPEC.md](RECONCILE_FALLBACK_SPEC.md):** Adding an optional `settings.fallback_subscription_tier` field to `entitlements.json` (leniently decoded so legacy jobs ignore it) to explicitly designate the native auto-assign fallback tier, exempting it from membership revocation even when overlapped with configured groups and logging overlap/missing-pool warnings.

## 17. Documents to update at implementation

- **`docs/TDD.md`:** the reconcile workflow, its job definition, the environment table, and section 7 retry implementation details.
- **`README.md`:** the job table, environment table, deploy example, and reconcile output example.
- **`AGENTS.md`:** workflows, key files (including `internal/adapters/retry` and `internal/services/reconcile.go`), environment table, and known constraints (section 3 observed behavior, SDK doc discrepancy, no-op rule, and decoupling from legacy services).
- **`docs/PRD.md` FR-05:** self-healing no longer applies to members whose record is stale.
- **Rev 4:**
  - `README.md` and `docs/TDD.md` explain the two reconcile `WARN` messages (external modification, tier without a pool), what an operator should check for each, and the count definitions in section 11.
  - `docs/TDD.md` and `AGENTS.md` describe the up-front target check for all locations (section 8.2) and the tier-without-pool handling (section 6.3). `AGENTS.md`'s error-handling table gets a row for the tier-without-pool case.
