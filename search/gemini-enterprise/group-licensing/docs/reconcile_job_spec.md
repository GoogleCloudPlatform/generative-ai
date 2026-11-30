# Reconcile Job Specification

- **Status:** Draft for review
- **Date:** 2026-11-30
- **Scope:** A new `JOB_TYPE=reconcile` workflow. The `joiner` and `garbage_collection` workflows do not change.
- **Read first:** [TDD.md](TDD.md) and [PRD.md](PRD.md)

## 1. Summary

`reconcile` is a third workflow in the same binary. On each scheduled run it brings every configured project and location to the state the entitlement config describes, in this order:

1. Revoke licenses that are stale or no longer justified by group membership.
2. Move users whose tier changed.
3. Grant licenses to entitled users who have none.

It exists because the `joiner` and `garbage_collection` pair has four problems that neither job can fix alone:

| Problem | Cause |
|---|---|
| Revoke and re-grant loop | GC revokes a stale user who is still in an entitled group. Joiner grants the license back on its next run. |
| Fallback users | GC cannot tell an auto-assigned fallback license from a group-granted one. With group evaluation on, it revokes every fallback user. With `GC_SKIP_GROUP_EVAL=true`, it revokes no one for leaving a group. |
| Rewrites | Joiner sends a grant for every group member on every run, which changes `updateTime` on licenses that did not change. |
| Seat reuse | Seats freed by GC are not available to joiner until joiner's next run. |

Reconcile reads group membership and license state together. That lets it skip stale users when granting, leave fallback licenses alone, write only real changes, and free seats before it needs them.

## 2. Goals and non-goals

**Goals**

- One job on one schedule, reconciling each project and location.
- No revoke and re-grant loop for stale users.
- No write to a license that is already correct.
- No harm if the legacy jobs are left running against the same project by mistake (section 10).
- Runs from an existing `entitlements.json` with the existing service account.

**Non-goals**

- Changing the behavior, flags, or logs of `joiner` or `garbage_collection`.
- New ports, external APIs, IAM roles, or persistent state.
- Assigning the fallback tier. Native auto-assign does that at the user's next sign-in.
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

### 4.3 Pools

A pool is one `licenseConfig` resource. A key can map to several pools, because a billing account can hold several subscriptions for one SKU.

| Term | Meaning for location L |
|---|---|
| Managed pools | The pools of every key configured in the project's entries for L. |
| Fallback pools | If `settings.fallback_subscription_tier` is set, the active pools of that SKU in this project and L. Otherwise none. |
| Membership-enforced pools | Managed pools minus fallback pools. A license here must be justified by group membership. |
| Unmanaged pools | Every other pool. |

- **Already correct:** the user holds an `ASSIGNED` license in any pool of their target key.
- **Pool matching:** a license's `LicenseConfigPath` is matched to index entries on the location and `licenseConfig` ID parsed from the path, not on the whole string. A project ID in one path and a project number in the other then cannot cause a mismatch. A path that does not parse is an unknown, unmanaged pool.
- **Downgrade:** a move where the target key's SKU has lower precedence than the held pool's SKU.
- **Upgrade:** every other move. This includes a move from a pool whose SKU is unknown, and a move between two subscriptions of the same SKU.

## 5. Configuration

### 5.1 Job settings

| Variable | Under `JOB_TYPE=reconcile` |
|---|---|
| `JOB_TYPE` | `reconcile` |
| `DRY_RUN` | Supported. See section 8.5. |
| `DIRECT_LAW` | Supported, with the entitlement rule in section 4.2. |
| `GC_GROUP_CACHING_MODE` | Ignored. Group lists are always cached. |
| `GC_SKIP_GROUP_EVAL` | Not defined yet. See open item O2. |
| `CLOUD_RUN_TASK_INDEX`, `CLOUD_RUN_TASK_COUNT` | Unchanged. Projects are sharded by the same deterministic partition. |

Reconcile is deployed as one Cloud Run Job definition on one Cloud Scheduler trigger. It needs the IAM roles and OAuth scopes already documented for the legacy jobs, and nothing more.

### 5.2 `entitlements.json`

Reconcile MUST run from an existing config file with no changes. One optional field is added:

```json
{
  "billing_account_id": "ABCDE-12345-FGHIJ",
  "projects": {
    "customer-project-alpha": [
      {
        "subscription_tier": "SUBSCRIPTION_TIER_SEARCH_AND_ASSISTANT",
        "location": "global",
        "groups": ["group-power-users@example.com"]
      }
    ]
  },
  "settings": {
    "staleness_threshold_days": 30,
    "fallback_subscription_tier": "SUBSCRIPTION_TIER_ENTERPRISE"
  }
}
```

| Field | Type | Required | Description |
|---|---|---|---|
| `settings.fallback_subscription_tier` | string, a `SubscriptionTier` value | No | The tier that native auto-assign gives to users who are in no configured group. It applies to every configured project and location. An empty string means absent. |

**What reconcile does with the field**

1. It identifies the fallback pools (section 4.3).
2. It never revokes a license in a fallback pool for lack of group membership, even if the same tier is also configured for groups. The staleness check still applies.
3. If the tier is also configured for groups in a project and location, it logs one `WARN` for that project and location per run.
4. If a configured project and location has no active pool of that tier, it logs one `WARN` per run.

Reconcile does not use the field to assign or move anyone onto the fallback tier.

**When the field is absent**

Only tiers that are not in the config are unmanaged. The auto-assign default tier MUST NOT then be configured for groups in the same project and location. Nothing enforces this. If it happens, reconcile revokes non-members on that tier every run and auto-assign hands the seat back at the next sign-in, which fails when the pool is full.

**Caution**

Setting the field means that leaving a group no longer removes a license on that tier. Set it only when native auto-assign is on and uses that tier as its default.

**How the legacy jobs ignore it**

- Deployed images of `joiner` and `garbage_collection` parse the config with `json.Unmarshal`, which drops unknown fields.
- In the new image, the legacy workflows MUST NOT read or validate the field, and no value of it may stop them. The field MUST therefore be decoded in a way that cannot fail `config.Load`, for example as `json.RawMessage` that only reconcile interprets.
- Reconcile validates the field at startup. A value that is not a string, or not a recognized SKU, is a startup failure.
- The field MUST NOT be expressed as an entry under `projects`. Legacy validation requires every entry to have groups and would reject the file.

## 6. Decision rules

### 6.1 Licenses in state `ASSIGNED`

Rows are evaluated in order. The first match decides.

| # | Condition | Action |
|---|---|---|
| 1 | The record is stale | Revoke (reason: stale). Applies to every pool. |
| 2 | The user is in the cached membership for L and is already correct | None. No write. |
| 3 | The user is in the cached membership for L and the move is a downgrade | Confirm (section 6.3), then downgrade in place. |
| 4 | The user is in the cached membership for L, any other case | Upgrade in place. |
| 5 | The user is not in the cache and the license is in a membership-enforced pool | Check with `HasMember` (section 6.3). Revoke only if the user is in none of L's groups (reason: unentitled). |
| 6 | The user is not in the cache and the license is in a fallback or unmanaged pool | None. |

Rows 3 and 4 also apply when an entitled user holds a fallback or unmanaged license: they are moved to their entitled tier, as joiner does today.

Records in any other state are never written by the revoke phase.

### 6.2 Entitled users with no `ASSIGNED` license in L

| # | Condition | Action |
|---|---|---|
| 1 | The user's license was revoked earlier in this run | None. |
| 2 | No license record exists | Grant. |
| 3 | A record exists and is not stale | Grant. |
| 4 | A record exists and is stale | Hold back, and count it. |

- Row 3 covers users who were denied at sign-in (B1, B3), users whose license was removed by mistake, and users who left a group and came back while still active.
- Row 4 is what prevents the revoke and re-grant loop. A stale user gets a license again only after they try to sign in.
- With `staleness_threshold_days = 0` nothing is ever stale, so every entitled user is granted, as joiner does today.

### 6.3 Membership checks

**Cache.** Each distinct group is listed once per run with `ListMembers` and the result is shared across projects and locations. Only `USER` members are kept. Lookups use normalized addresses (section 8.4).

**Before revoking for lack of membership (6.1 row 5).** Call `HasMember` for each group in L's entries. Any `true` keeps the license unchanged. This is GC's existing safeguard against aliases and truncated listings, limited to L's groups.

**Before a downgrade (6.1 row 3).** Call `HasMember` for the groups of the tier the user currently holds. Those are the groups of every entry in L whose key's pools contain the held pool.

- Any `true` cancels the downgrade. The license stays as it is.
- If the held tier has no configured groups in L, there is nothing to check and the move proceeds.

**Invalid member key.** If `HasMember` returns `ErrInvalidMemberKey`, skip the user: no revoke, no downgrade, and one `WARN` with `problematic_username`.

`HasMember` is called with the principal stored on the license record.

The check before a downgrade is for reconcile only. GC's membership logic MUST NOT change.

## 7. Worked scenarios

| Scenario | What reconcile does |
|---|---|
| A group member stops signing in | After the threshold, revokes the license as stale and does not grant it again. When the user tries to sign in and is denied, `lastLoginTime` advances, and the next run grants. |
| The same, with native auto-assign on | Revokes as stale. The user gets the fallback tier at their next sign-in, and the next run moves them up to their entitled tier. |
| A member leaves every group for a managed tier | After `HasMember` confirms, revokes as unentitled. With auto-assign on, the user gets the fallback tier at their next sign-in. |
| A member moves from a higher-tier group to a lower-tier group | After `HasMember` confirms they left the higher tier's groups, downgrades in place. |
| A license is removed by mistake from an active member | Grants it back on the next run. |
| A new member who has never signed in | Grants. The user has `staleness_threshold_days` from record creation to sign in. After that the license is revoked as stale and held back until their first attempt. |
| A non-member holds an auto-assigned fallback license | Leaves it alone until it goes stale. |

## 8. Algorithm

### 8.1 Once per run

1. `FetchLicenseConfigIndex`.
2. `ResolveProjectNumber` for each project in this task's shard.
3. Capture `now`.

Group lists are fetched on first use and cached for the rest of the run.

### 8.2 Per project and location

The steps run in this order for each location L. The order is mandatory, so that seats are freed before they are needed.

1. **Resolve targets.** Build L's entitlement map from the group cache. Every target key that at least one user maps to MUST resolve to at least one pool. Otherwise the project fails before any write, with the same error joiner returns.
2. **Scan and revoke.** Page through `ListUserLicenses` for L and classify each record with section 6.1.
   - Flush revocations at the end of each page.
   - Queue moves.
   - For each entitled user, remember whether a record exists, its stored principal, and whether it is stale.
3. **Downgrades.** Confirm each, then apply.
4. **Upgrades.**
5. **New grants**, by section 6.2.

License pages are not accumulated. Memory is bounded by one location's entitlement map and its queued moves.

### 8.3 Writes

- **Revokes** are `LicenseActionRevoke` updates with the stored principal, in chunks of at most `MaxBatchSize`. Grants and revokes are never mixed in one call.
- **Moves and grants** are `LicenseActionGrant` updates that carry the target pool's path. They are grouped by target key, sorted by normalized address within a group, and sent pool by pool in index order.
- **Exhaustion** is handled as in `JoinerService.grantBatch`. On `ErrLicensesExhausted`: fetch usage stats for the log, retry one by one, carry the remainder to the key's next pool, and soft-fail whoever is left after the last pool.
- A soft-failed move leaves the user on their current seat (assumption A1) and is retried on the next run.
- **No-op rule:** reconcile MUST NOT send a write for a license that is already correct. A second run with no change in groups, licenses, or sign-ins therefore issues no write calls, apart from retrying users who were soft-failed.

### 8.4 Email handling

- **Matching** between group members and license records uses the normalized address (trimmed and lowercased), as GC's cache does today.
- **Existing records** are written with the principal exactly as stored on the record. The API treats it as immutable.
- **New records** are created with the address exactly as Cloud Identity returned it, which is what joiner sends.

### 8.5 Dry run

No write call is made. Every phase still runs and counts the actions it would have taken. Pool exhaustion is not simulated. The counting is a proposed default; see open item O3.

## 9. Error handling

| Condition | Class | Behavior |
|---|---|---|
| `ErrLicensesExhausted` on a grant or move | Soft | Section 8.3. Counted in `licenses_soft_failed`. Exit 0. |
| `ErrInvalidMemberKey` from `HasMember` | Soft | Skip the user. `WARN` with `problematic_username`. |
| Group listing reaches `MaxPagesPerGroup` | Soft | `WARN` and continue with the partial list. The `HasMember` checks protect revocations and downgrades. |
| License listing reaches `MaxPagesPerGroup` | Soft | `WARN`. Revocations and moves from the pages read stand. New grants are skipped for that location, because "no record" can no longer be told from "not listed". |
| `ErrAPIRateLimited` and every other error | Hard | Return the error. The run stops and the job exits 1, as in the legacy jobs. |

A hard failure can leave a project with revocations applied and grants pending. The next run completes it, because every step is idempotent.

## 10. Coexistence with the legacy jobs

If an admin deploys reconcile and leaves `joiner` and `garbage_collection` running against the same project, the result MUST be no worse than the legacy pair alone.

| Interaction | What happens | Compared with the legacy pair |
|---|---|---|
| Joiner re-grants stale users reconcile holds back | Revoke and re-grant loop | Same |
| Joiner's rewrites | `updateTime` churn. No effect on reconcile's decisions. | Same |
| Joiner re-stamps users onto a key's first pool | Reconcile accepts any pool of the key | No conflict |
| GC's staleness check | Same clock, so both pick the same users. Whichever runs first revokes. | No conflict |
| GC's membership check with group evaluation on | Revokes non-member fallback users that reconcile leaves alone | Same as GC alone |
| Reconcile's per-location grants and revokes | Joiner and GC do not undo them | No conflict |

The mistake costs reconcile's improvements while it lasts. It does not cost correctness.

To keep this true, reconcile MUST:

1. Use the same staleness clock as GC (section 4.1).
2. Resolve direct-law entitlements as joiner does (section 4.2). Otherwise the two jobs move a user back and forth between subscriptions.
3. Create new records with the address form joiner uses, and match existing records case-insensitively (section 8.4). Otherwise the two jobs could create two records for one person.
4. Need nothing in `entitlements.json` that the legacy jobs reject (section 5.2).

## 11. Observability

Inherited from the legacy jobs:

- Structured JSON through `log/slog`, with the logger from `middleware.LoggerFromContext`.
- `workflow` (here `reconcile`) and `task_index` on every line.
- No user address at `INFO` or above, except `problematic_username`.

The summary line and a per-project line carry the fields below. The names are proposed; see open item O4.

| Field | Meaning |
|---|---|
| `duration_ms`, `dry_run`, `direct_law_mode` | As in the legacy jobs. |
| `groups_processed` | Group references evaluated, counted as joiner counts them. |
| `users_evaluated` | `ASSIGNED` licenses evaluated. |
| `licenses_revoked_stale` | Revoked by 6.1 row 1. |
| `licenses_revoked_unentitled` | Revoked by 6.1 row 5. |
| `licenses_downgraded`, `licenses_upgraded` | Moves applied. |
| `licenses_granted` | New grants applied. |
| `licenses_held_back_stale` | Entitled users not granted because their record is stale. |
| `licenses_soft_failed` | Grants and moves left unseated after the last pool. |
| `licenses_unchanged` | Already correct. |

**Optional warning for a forgotten joiner** (open item O5). Count the licenses revoked as stale whose `updateTime` is later than `lastSeen + staleness_threshold_days`. Reconcile never writes to a stale user's license, so each of these was granted or rewritten by something else after the user went stale. Log the count as `licenses_regranted_while_stale` and emit a `WARN` when it is not zero. A non-zero count on every run means the legacy joiner is still running against the project. This would be the only use of `updateTime`, and it is not a decision input.

## 12. Code changes

Hexagonal layering applies. The new service imports ports only.

| File | Change |
|---|---|
| `internal/models/enums.go` | Add `WorkflowReconcile = "reconcile"`. |
| `internal/config/job_settings.go` | Accept `reconcile` as a `JOB_TYPE`. |
| `internal/config/config.go` | Add the optional `settings.fallback_subscription_tier`, decoded leniently (section 5.2). Add validation that only reconcile calls. `Load` and `validate` behave as today for the legacy job types. |
| `internal/models/types.go` | Add `SKU` to `LicenseConfigEntry`. Optional: add `UpdateTime` to `UserLicense` (O5). |
| `internal/adapters/discoveryengine/adapter.go` | Populate `LicenseConfigEntry.SKU` in both index modes. Optional: map `update_time` (O5). The state mapping does not change. |
| `internal/models/dto/sync.go` | Add reconcile request and response types. |
| `internal/services/reconcile.go` | New `ReconcileService` holding the `IdpClient`, `GeminiClient`, and `ResourceManagerClient` ports. |
| `cmd/job/main.go` | Dispatch `WorkflowReconcile` in step 7. |

- No port changes, so `mocks_test.go` needs no new methods.
- `LicenseConfigEntry.SKU` is needed because the direct-law index key carries no SKU. Without it, fallback pools and the tier of a held pool cannot be resolved in that mode. The field is additive.
- `joiner.go` and `gc.go` keep their behavior. Shared logic (the staleness clock, batching, exhaustion handling) MAY be extracted into helpers they also call, provided every existing test passes without edits (section 13.1).

## 13. Tests

All tests are unit tests under the repo conventions:

- white-box, in the package under test;
- table-driven with `t.Run`;
- port mocks from `internal/services/mocks_test.go`;
- config fixtures written to `t.TempDir()`;
- adapter tests through the package-private `newWith*` constructors;
- no credentials and no network.

`go test ./...` and `go vet ./...` MUST pass.

### 13.1 Existing tests

- Every existing test MUST pass without edits. The changes in section 12 are additive, so an existing test that needs editing signals a change in legacy behavior.
- Two existing tests call unexported code directly, which fixes its shape. Extracting shared helpers MUST leave both as they are:
  - `TestJoinerService_collectGroupMembers_PageLimitReached` fixes the `collectGroupMembers` signature and the `userEntitlement` type.
  - `TestGCService_processProject_PageLimitReached` fixes the `GCService.processProject` signature.
- The new `reconcile_test.go` shares package `services` with the joiner and GC tests. It reuses their helpers and mocks (`boolPtr`, `projectNumber`, `licenseIndexForProject`, `MockIdpClient`, `MockGeminiClient`, `MockResourceManagerClient`). Redeclaring any of them does not compile.

### 13.2 Additions to existing test files

| File | Add |
|---|---|
| `internal/config/job_settings_test.go` | A `JOB_TYPE=reconcile` case in the `TestLoadJobSettings` table. Cases for `GC_SKIP_GROUP_EVAL` under reconcile once O2 is decided. |
| `internal/config/config_test.go` | `fallback_subscription_tier` absent, empty, valid, not a recognized SKU, and not a string. Each case checks the reconcile validation result, and that `Load` succeeds exactly as it does without the field. |
| `internal/models/enums_test.go` | `WorkflowReconcile` in `TestWorkflowType_Values`. |
| `internal/models/dto/sync_test.go` | For the reconcile request and response types, the same `Validate`, request-ID, and zero-value tests the existing types have. |
| `internal/adapters/discoveryengine/adapter_test.go` | `LicenseConfigEntry.SKU` in the `TestAccumulateLicenseConfigs_*` cases, for automatic and direct-law modes. A `NO_LICENSE_ATTEMPTED_LOGIN` record is returned as a non-assigned record with `lastLoginTime` and `createTime` populated, which rule 6.2 depends on. If O5 is adopted: `update_time` mapped, and absent. |

No test changes are needed in:

- `internal/services/mocks_test.go`, because no port changes;
- `internal/adapters/cloudidentity/adapter_test.go` and `internal/middleware/logging_test.go`, because that code does not change.

`cmd/job/main.go` has no tests today. Its new dispatch branch stays untested, like the existing branches.

### 13.3 New file: `internal/services/reconcile_test.go`

Cases that assert on a warning capture log output by replacing `slog.Default()` for the test and restoring it in `t.Cleanup`. `middleware` offers no way to put a logger into the context from another package. These cases MUST NOT run in parallel.

**Staleness and grants** (sections 4.1 and 6.2)

1. A stale assigned license is revoked whether its pool is managed, fallback, or unmanaged, and the user is not granted in the same run.
2. An entitled user with no assigned license:
   - is held back when their record is stale;
   - is granted with the stored principal when their record is not stale;
   - is granted with the address as Cloud Identity returned it when no record exists.
3. With `staleness_threshold_days = 0`, nothing is revoked as stale and every entitled user without a license is granted.
4. The staleness clock agrees with GC for: a recent sign-in, an old sign-in, and no sign-in with a recent, an old, and an absent `createTime`. If one shared function serves both jobs, one table test of that function covers this.

**No-op rule and matching** (sections 4.3, 8.3, and 8.4)

5. An already-correct license produces no write, including one in a key's second pool. A second run issues no writes.
6. Matching ignores case and surrounding whitespace.
7. A held pool matches its index entry when the two paths differ only in project ID versus project number. A path that does not parse is treated as unmanaged.

**Membership** (sections 6.1 and 6.3)

8. A non-member in a membership-enforced pool is revoked when `HasMember` is false for all of L's groups, kept when any is true, and skipped with a warning on `ErrInvalidMemberKey`.
9. A non-member in an unmanaged pool or a fallback pool is left alone.
10. Members whose type is not `USER` are ignored.
11. A group shared by several projects and locations is listed once per run.
12. Group and license listings that span several pages are read in full.

**Fallback tier** (section 5.2)

13. When the fallback tier is also configured for groups, a non-member keeps the license and one warning is logged.
14. When a configured project and location has no active pool of the fallback tier, one warning is logged.
15. An entitled user who holds a fallback or unmanaged license is moved to their entitled tier.

**Moves** (sections 6.1, 6.3, and 8.2)

16. A downgrade is cancelled when `HasMember` is true for a held-tier group, applied when false, and skipped on `ErrInvalidMemberKey`. It proceeds without a check when the held tier has no configured groups.
17. Writes within a location are ordered: revokes, downgrades, upgrades, grants.
18. In direct-law mode the last listed entry wins, and already correct means the same subscription.

**Locations** (section 4)

19. A user entitled in two locations is granted in both. A license in L is not justified by a group that appears only in another location's entries.

**Batching and exhaustion** (section 8.3)

20. More than `MaxBatchSize` revocations, and more than `MaxBatchSize` grants, are split into chunks. Grants and revokes never share a call.
21. A grant into a full pool and an upgrade into a full pool each go one by one, spill to the key's next pool, then soft-fail. No revoke is sent for the user being upgraded.
22. Updates within a group are sent in the same order on every run.

**Errors and limits** (section 9)

23. A license listing that reaches `MaxPagesPerGroup` skips new grants for that location and logs a warning. A group listing that reaches it logs a warning and the run continues.
24. A target key with no pool fails the project before any write.
25. A hard error from each port method is returned, and no later write is sent.
26. A cancelled context returns an error before any port call.

**Dry run and reporting** (sections 8.5 and 11)

27. In a dry run, `BatchUpdateUserLicenses` is never called and the counts reflect the planned actions.
28. A run that exercises every action reports the right count in each field of section 11.
29. Log output at `INFO` and above contains no user address, except in `problematic_username`.
30. If O5 is adopted: a stale license whose `updateTime` is later than `lastSeen` plus the threshold is counted in `licenses_regranted_while_stale` and triggers the warning.

## 14. Behavior changes from the legacy jobs

| Area | Legacy | Reconcile |
|---|---|---|
| Stale user in an entitled group | GC revokes, joiner re-grants | Revoked once. Granted again only after a sign-in attempt. |
| License already correct | Joiner rewrites it every run | No write |
| User entitled in two locations of one project | Joiner grants one license, for the best tier across locations | One license per entitled location |
| Groups that justify a license in location L | GC: any group in the project | Only groups in L's entries |
| Non-member on an unconfigured or fallback tier | GC revokes, unless `GC_SKIP_GROUP_EVAL=true` | Left alone. Staleness still applies. |
| Downgrade | Joiner applies whatever the group lists say | Confirmed with `HasMember` first |
| Seats freed by revocation | Available at joiner's next run | Available in the same run |
| Group listing | Per project in joiner, optional cache in GC | Once per run, shared |
| Self-healing (PRD FR-05) | Any group member without a license is granted | The same, unless the member's record is stale |

## 15. Assumptions and known limitations

**Assumptions**

- **A1.** Moving a user to a full pool fails with `ErrLicensesExhausted` and leaves them on their current seat. Not tested. Joiner already relies on it.
- **A2.** A grant that names a different pool moves an assigned user in place. Joiner already relies on it.
- **A3.** The behavior in section 3 is stable. It contradicts the SDK documentation in one place, so it could change. If a denied sign-in stopped advancing `lastLoginTime`, returning users would stay held back and `licenses_held_back_stale` would keep growing.

**Known limitations**

- **L1. Aliases.** A license stored under an alias of a group member's address is not matched to that member. Reconcile keeps it, because `HasMember` succeeds, and may grant the member a second license. The legacy jobs behave the same.
- **L2. Manual assignment to a stale user** is revoked on the next run unless the user signs in first. GC behaves the same.
- **L3. Manual removal from an entitled, recently active user** is undone on the next run. Remove the user from the group instead. Joiner behaves the same.
- **L4. The fallback tier is one global setting, identified by SKU.** In direct-law mode it covers every pool of that SKU.
- **L5. Full pools.** If every pool involved is full, moves that depend on each other can all soft-fail. They are retried on the next run.
- **L6. Active sessions.** What happens to a session that is active when its license is revoked has not been tested.
- **L7. Forgotten legacy jobs.** While the legacy joiner also runs against a project, the loop and the rewrites return (section 10).

## 16. Open items

### 16.1 Awaiting a decision

| # | Item | Proposed default |
|---|---|---|
| O1 | How far the check before a downgrade goes. With only the held tier checked, a cache miss in a middle tier downgrades the user too far. | Check every tier between the target and the held tier, highest first, and keep the highest one confirmed. |
| O2 | `GC_SKIP_GROUP_EVAL=true` under reconcile | Fail at startup with a clear error. |
| O3 | What dry-run counts mean | Planned actions, with exhaustion not simulated. |
| O4 | Log field names | Section 11. |
| O5 | The warning for a forgotten joiner | Include it. |
| O6 | Schedule interval. It sets revocation latency (the PRD asks for under 24 hours), grant latency, and how long a returning user waits after a denied sign-in. | 6 hours or less. |
| O7 | Scope of the fallback field | One global SKU, as specified. Alternatives: per project and location; a subscription-ID form for direct-law; reading the user store's `defaultLicenseConfig` instead. |
| O8 | Testing assumption A1 once | Optional. |

### 16.2 Details this spec filled in

These were not discussed and are open to change:

- `now` is captured once per run.
- Target keys are validated before any write for a project.
- A truncated license listing skips new grants for that location.
- Moves and grants are sent in a deterministic order within a group.
- Moves between subscriptions of the same SKU, and moves from a pool of unknown tier, run in the upgrade phase.
- An entitled user on a fallback or unmanaged tier is moved to their entitled tier, as joiner does today.
- The placement and behavior of `fallback_subscription_tier` in section 5.2: under `settings`, global, exempt from membership revocation, two warnings, lenient decoding.
- The `SKU` field on `LicenseConfigEntry`.

## 17. Documents to update at implementation

- **`docs/TDD.md`:** the reconcile workflow, its job definition, the environment table, and the new config field.
- **`README.md`:** the job table, environment table, config field, deploy example, and output example.
- **`AGENTS.md`:** workflows, key files, the environment table, and known constraints (the behavior in section 3, the documentation discrepancy, and the no-op rule).
- **`docs/PRD.md` FR-05:** self-healing no longer applies to members whose record is stale.
