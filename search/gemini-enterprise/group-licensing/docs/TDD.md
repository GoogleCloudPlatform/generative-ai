# **Technical Design Document: Gemini Enterprise License Management Utility**

## **1. Overview**

This document outlines the technical design for a standalone utility that provides robust, policy-driven license management for Gemini Enterprise. The solution addresses the need for granular, group-based license assignment, which is a critical requirement for large enterprise customers. It is designed to be deployed and managed by the customer within the customer's own Google Cloud project.

The core of the utility is a **Cloud Run Job** that executes scheduled reconciliation and garbage-collection tasks based on a provided JSON configuration.

## **2. Core Application Design & Hosting**

### **2.1. Artifact**

The utility will be delivered as a **Cloud Run Job** container image. This encapsulates all application logic, ensuring consistency and simplifying deployment.

### **2.2. Hosting**

The utility is designed for deployment on **Cloud Run Jobs**. This provides a fully managed, serverless environment that runs to completion and exits — there is no persistent HTTP server. The job scales to zero between executions, minimizing operational overhead and cost.

### **2.3. Performance & Execution**

The utility operates on an eventually consistent model — there is no requirement for "always-on" operation or sub-second response times. Jobs are triggered by Cloud Scheduler on a periodic basis and run to completion.

Cloud Run Jobs support a task timeout of up to **168 hours**, which accommodates organizations with very large user populations. Native task-level parallelism is available via `CLOUD_RUN_TASK_INDEX` and `CLOUD_RUN_TASK_COUNT` environment variables (injected automatically by Cloud Run), allowing the configured project list to be sharded across multiple concurrent task instances.

## **3. Data Storage & Configuration**

The utility uses a JSON-based configuration model which is persisted to Google Cloud Secret Manager.

### **3.1. Entitlement Configuration (Secret Manager)**

Configuration is supplied by administrators as a JSON object stored in **Google Cloud Secret Manager**. This secret is mapped as a **volume mount** to the Cloud Run Job, allowing the utility to read the configuration from a local file path (e.g., `/run/secrets/entitlements.json`) at runtime. This approach ensures that group mappings are managed securely and can be updated independently of the function code.

**Example Configuration Structure:**

```json
{
  "billing_account_id": "ABCDE-12345-FGHIJ",
  "projects": {
    "customer-project-alpha": [
      {
        "subscription_tier": "SUBSCRIPTION_TIER_ENTERPRISE",
        "location": "global",
        "groups": [
          "group-data-scientists@example.com",
          "group-senior-devs@example.com"
        ]
      },
      {
        "subscription_tier": "SUBSCRIPTION_TIER_AGENTSPACE_BUSINESS",
        "location": "global",
        "groups": [
          "group-marketing@example.com",
          "group-sales@example.com",
          "group-general-staff@example.com"
        ]
      }
    ]
  },
  "settings": {
    "staleness_threshold_days": 30
  }
}
```

**Top-level fields:**

| Field | Type | Required | Description |
| ----- | ----- | ----- | ----- |
| `billing_account_id` | string | Yes | The Google Cloud billing account ID associated with the managed projects. |
| `projects` | object | Yes | Map of Google Cloud project ID → list of entitlement entries. |
| `settings.staleness_threshold_days` | integer | No | Users inactive beyond this many days are revoked. `0` (default) disables the staleness check. |

**Per-project entry fields:**

Each project maps to an ordered array of entitlement entries. A project may have multiple entries — one per SKU/location combination.

| Field | Type | Required | Description |
| ----- | ----- | ----- | ----- |
| `subscription_tier` | string | Yes | The Gemini SKU to assign. Must be a valid `SubscriptionTier` enum value (see section 5.4). |
| `location` | string | Yes | Geographic region for license management. Must be one of: `global`, `us`, `eu`. |
| `groups` | array of strings | Yes | List of Google Group email addresses whose members are entitled to this SKU. |
```

## **4. Job Definitions & Triggers**

The utility is packaged as a single container image and supports **three Cloud Run Job workflows**, selected via the `JOB_TYPE` environment variable. New deployments can run a single `reconcile` job definition instead of pairing the legacy `joiner` and `garbage_collection` jobs. Jobs are triggered by Cloud Scheduler via the Cloud Run Jobs API.

| Job Definition | `JOB_TYPE` | Schedule | Description |
| ----- | ----- | ----- | ----- |
| `gemini-box-office-reconcile` | `reconcile` | Every 6 hours | Unified reconciliation: revokes stale/unentitled licenses, applies tier downgrades and upgrades, and grants missing licenses to active members in one pass without no-op rewrites. |
| `gemini-box-office-joiner` | `joiner` | Daily (24hr) | Legacy workflow: finds and grants licenses to members of entitled groups. |
| `gemini-box-office-gc` | `garbage_collection` | Every 6 hours | Legacy workflow: finds and revokes licenses from stale or unentitled users. |

### **4.1. Environment Variables**

| Variable | Source | Description | Default |
| ----- | ----- | ----- | ----- |
| `JOB_TYPE` | Job definition | Selects the workflow to execute (`reconcile`, `joiner`, or `garbage_collection`). Required. | — |
| `DRY_RUN` | Job definition / per-execution override | When `true`, evaluation runs in full but no write API calls are made. Can be overridden per execution via the Cloud Scheduler request body. | `false` |
| `DIRECT_LAW` | Job definition | When `true`, assigns by admin-specified `subscription_id` (last listed config entry wins). Supported by all workflows. | `false` |
| `GC_SKIP_GROUP_EVAL` | Job definition | When `true`, `garbage_collection` skips group membership checks and revokes on staleness only. Ignored by `reconcile`. | `false` |
| `GC_GROUP_CACHING_MODE` | Job definition | When `true`, `garbage_collection` pre-fetches group members into memory. Ignored by `reconcile` (which always caches groups). | `false` |
| `CLOUD_RUN_TASK_INDEX` | Injected by Cloud Run | 0-based index of this task instance. Used to shard the project list. | `0` |
| `CLOUD_RUN_TASK_COUNT` | Injected by Cloud Run | Total number of concurrent task instances. | `1` |

### **4.2. Project-Level Sharding**

When `CLOUD_RUN_TASK_COUNT` is greater than `1`, each task instance processes only the projects assigned to it: projects where `projectIndex % CLOUD_RUN_TASK_COUNT == CLOUD_RUN_TASK_INDEX`. This allows all configured projects to be processed in parallel with no shared state between tasks.

## **5. Detailed Workflows & External API Integrations**

The utility supports three reconciliation workflows: the legacy `joiner` and `garbage_collection` pair, and the unified `reconcile` workflow.

### **5.1. Workflow 1: Bulk "Joiner" Job (Scheduled: 24hr)**

* **Trigger:** Cloud Scheduler via the Cloud Run Jobs API (`JOB_TYPE=joiner`).
* **External APIs:**
  1. **Cloud Identity Admin API:** [`members.list`](https://developers.google.com/workspace/admin/directory/reference/rest/v1/members/list) — Go client: [`google.golang.org/api/admin/directory/v1`](https://pkg.go.dev/google.golang.org/api/admin/directory/v1)
  2. **Discovery Engine API:** [`batchUpdateUserLicenses`](https://cloud.google.com/go/discoveryengine/apiv1), [`licenseConfigsUsageStats.list`](https://cloud.google.com/go/discoveryengine/apiv1)
* **Flow:**
  1. For each group in the configuration, it calls the **Cloud Identity Admin API's** `members.list` method (with `includeDerivedMembership=true`).
  2. The job handles cursor-based pagination to traverse all members, including those in nested groups.
  3. For each member that is a `User`, it calls the **Discovery Engine API** (`batchUpdateUserLicenses`) to assign the license. This operation is idempotent.

* **License Pool Exhaustion Handling:**
  A billing account may have multiple active subscriptions for the same SKU. At startup, the joiner fetches all `BillingAccountLicenseConfig` records and builds an index keyed by `(SKU, ProjectNumber, Location)`. Each key maps to an ordered slice of `LicenseConfigEntry` values — one per distinct subscription pool — so that all seat capacity is visible and no pool is silently discarded.

  If a `batchUpdateUserLicenses` call fails because a pool is exhausted, the job does **not** treat this as a fatal error. Instead it:
  1. Calls `licenseConfigsUsageStats.list` for the affected project to retrieve and log the current `available` seat capacity (for observability).
  2. Falls back to a **1-by-1 sequential assignment** for the failed batch. This ensures that users who already hold a license (no-ops) do not strand seats by artificially masking capacity.
  3. Halts the 1-by-1 assignment the moment `batchUpdateUserLicenses` returns `ErrLicensesExhausted` for a single user, confirming the pool is now truly at zero capacity.
  4. Carries the remaining (ungranted) users forward to the next subscription pool for the same SKU, if one exists, and repeats the batch assignment.
  5. After all pools for a SKU are exhausted, soft-fails any users still unseated: logs a `WARN` entry per exhausted pool and continues to the next batch or project. The job exits `0`.

  Each user appears in at most one successful `batchUpdateUserLicenses` call — users do not advance to the next pool if they were already granted a seat. The `licenses_soft_failed` count in the final summary reflects only users who could not be seated across all pools for their SKU.

### **5.2. Workflow 2: Bulk "Garbage Collection" Job (Scheduled: 6hr)**

* **Trigger:** Cloud Scheduler via the Cloud Run Jobs API (`JOB_TYPE=garbage_collection`).
* **External APIs:**  
  1. **Discovery Engine API:** [`listUserLicenses`](https://cloud.google.com/go/discoveryengine/apiv1) and [`batchUpdateUserLicenses`](https://cloud.google.com/go/discoveryengine/apiv1).  
  2. **Cloud Identity Admin API:** [`members.hasMember`](https://developers.google.com/workspace/admin/directory/reference/rest/v1/members/hasMember) — Go client: [`google.golang.org/api/admin/directory/v1`](https://pkg.go.dev/google.golang.org/api/admin/directory/v1)
* **Flow:**  
  1. Iterates through all licensed users via the **Discovery Engine API** (`listUserLicenses`).  
  2. For each user, the job evaluates two deprovisioning conditions:
      - **Staleness**: If `staleness_threshold_days` is greater than `0`, checks whether the user's staleness reference date is more than `X` days ago. The reference date is chosen as follows: if `lastLoginTime` is set, it is used; if `lastLoginTime` is absent (the user has never logged in), `createTime` (the license assignment timestamp) is used instead, so that a recently provisioned account is not immediately revoked before the user has had a chance to sign in. If both timestamps are absent, the user is treated as immediately stale. Both timestamps are retrieved from the `UserLicense` object provided by the **Discovery Engine API**. Setting `staleness_threshold_days` to `0` (or omitting it) disables this check entirely — only entitlement is evaluated.
      - **Entitlement**: Calls the **Cloud Identity Admin API's** `members.hasMember` method to confirm if the user is still a member of any entitled group. If the API returns HTTP 400 (invalid member key — e.g. a typo'd email entered manually via the Discovery Engine UI), the user is skipped with a structured `WARN` log entry and the job continues; no revocation is performed for that user.
  3. If **either** condition is met (the user is stale OR no longer entitled), the utility calls the **Discovery Engine API** (`batchUpdateUserLicenses`) to revoke the license.

### **5.3. Workflow 3: Unified "Reconcile" Job (Scheduled: 6hr)**

* **Trigger:** Cloud Scheduler via the Cloud Run Jobs API (`JOB_TYPE=reconcile`).
* **External APIs:** Uses the same APIs, IAM roles, and OAuth scopes as Joiner and Garbage Collection:
  1. **Discovery Engine REST v1alpha:** `billingAccounts.billingAccountLicenseConfigs.list` and `projects.locations.userStores.licenseConfigsUsageStats.list`.
  2. **Cloud Resource Manager API v3:** `projects.get` (project ID → numeric project number).
  3. **Cloud Identity Admin API:** `members.list` (cached once per unique normalized group across the run) and `members.hasMember` (priority-ordered fallback for cache misses and downgrade confirmation).
  4. **Discovery Engine gRPC API:** `ListUserLicenses` and `BatchUpdateUserLicenses`.
* **Flow (per project):**
  1. **Resolve and check targets for every location (before any license read or write for the project):** For every distinct location `L` configured in the project, build `L`'s entitlement map from the shared run-scoped group cache (highest SKU precedence in automatic mode; last listed entry in direct-law mode) and verify that every target key with at least one cached user resolves to at least one pool in `LicenseConfigIndex`. If any location has a missing pool, fail the project before any `ListUserLicenses` or `BatchUpdateUserLicenses` call is made for that project.
  2. **Scan and revoke (per location `L`, in config order):** Page through `ListUserLicenses` for `L`. Match held pools on `(location, licenseConfigID)` to distinguish managed vs. unmanaged pools. Revoke stale licenses across all pools; keep already-correct licenses untouched (no-op rule, including secondary pools); queue cached downgrades and upgrades; run priority-ordered `HasMember` checks for cache misses on managed pools (keeping, re-tiering, or revoking — or leaving unchanged with a `WARN` if the matched tier has no pool in `LicenseConfigIndex`); leave non-members on unmanaged pools untouched. Flush revocations per page in `MaxBatchSize` chunks.
  3. **Downgrades (confirm then batch):** Confirm cached downgrades with priority-ordered `HasMember` checks strictly above the cached target up to and including the held tier (retargeting to intermediate qualified tiers if found; if a retargeted tier has no pool in `LicenseConfigIndex`, leave the license unchanged, count it in `licenses_unchanged`, and emit a `WARN` once per key per location), combine with confirmed downgrades from step 2, and apply in `MaxBatchSize` batches with multi-pool spill.
  4. **Upgrades (batched):** Apply queued upgrades in `MaxBatchSize` batches with multi-pool spill.
  5. **New grants (batched):** Evaluate entitled users without an `ASSIGNED` license in `L` (skipped if `ListUserLicenses` hit `MaxPagesPerGroup`). Hold back users whose existing non-assigned record is stale; grant non-stale existing records using their stored `UserPrincipal` and brand-new users using their Cloud Identity email. Apply in `MaxBatchSize` batches with multi-pool spill.
* **Observability:** Reconcile emits two operational `WARN` messages — external modification detected (`"Another system or admin is editing license assignments; therefore, Reconcile's system behavior may deviate from documentation or expectations"`, once per project when `licenses_regranted_while_stale > 0`) and tier without a pool (`"configured tier has no license pool; leaving matching licenses unchanged"`, once per key per location). See [README.md](../README.md#reconcile-counts-and-warnings) for full count definitions and operator guidance.

### **5.4. License Precedence Logic**

In scenarios where a user belongs to multiple groups mapped to different SKUs, the utility applies a hardcoded precedence ranking to ensure the highest entitlement is granted.

**Precedence Ranking (Highest to Lowest):**
1. `SUBSCRIPTION_TIER_SEARCH_AND_ASSISTANT`
2. `SUBSCRIPTION_TIER_ENTERPRISE`
3. `SUBSCRIPTION_TIER_SEARCH`
4. `SUBSCRIPTION_TIER_NOTEBOOK_LM`
5. `SUBSCRIPTION_TIER_AGENTSPACE_BUSINESS`
6. `SUBSCRIPTION_TIER_AGENTSPACE_STARTER`
7. `SUBSCRIPTION_TIER_FRONTLINE_WORKER`
8. `SUBSCRIPTION_TIER_FRONTLINE_STARTER`
9. `SUBSCRIPTION_TIER_ENTERPRISE_EMERGING`
10. `SUBSCRIPTION_TIER_EDU_PRO`
11. `SUBSCRIPTION_TIER_EDU`
12. `SUBSCRIPTION_TIER_EDU_PRO_EMERGING`
13. `SUBSCRIPTION_TIER_EDU_EMERGING`

If a user is eligible for multiple SKUs, the "Joiner" job will only attempt to assign the highest-ranked SKU. The "Garbage Collection" job will not revoke a higher-tier license if the user is still entitled to it, even if they are removed from a lower-tier group.

## **6. Authentication & Authorization** {#6.-authentication-&-authorization}

Two distinct layers of security must be implemented:

1. **Service-Level Authorization:** The utility's Cloud Run Job must run with a dedicated **Google Cloud Service Account**. This account requires the following IAM roles and OAuth scopes:

    **IAM Roles:**
    *   `roles/discoveryengine.admin`: Required to list and update user licenses.
    *   `roles/cloudidentity.groups.viewer`: Required to list group members and verify membership.
    *   `roles/secretmanager.secretAccessor`: Required to read the entitlement configuration mounted from Secret Manager.

    **OAuth Scopes:**
    *   `https://www.googleapis.com/auth/cloud-platform`
    *   `https://www.googleapis.com/auth/cloud-identity.groups.readonly`

    *Note: Domain-Wide Delegation is not required as the Cloud Identity API honors IAM-based permissions at the Organization/Folder level.*

2. **Trigger Authorization:** Access to the Cloud Run Jobs must be restricted to authorized callers. The Cloud Scheduler service account must be granted `roles/run.invoker` on each job resource. No HTTP endpoint is exposed.

## **7. Non-Functional Requirements** {#7.-non-functional-requirements}

* **API Rate Limiting & Concurrency:**
    *   **Request Batching:** The utility MUST utilize the `batchUpdateUserLicenses` endpoint to consolidate up to 100 license modifications (assignments or revocations) per API request, minimizing round-trip latency and quota consumption.
    *   **Backoff:** Exponential backoff with jitter is implemented in the adapter layer (`internal/adapters/retry`) using only the Go standard library (`go.mod` unchanged). Transient `429` (`ErrAPIRateLimited`, including Cloud Identity HTTP `403` responses with `rateLimitExceeded`, `userRateLimitExceeded`, or `quotaExceeded` reasons) and `5xx`/unavailable (`ErrAPIUnavailable`) errors are automatically retried up to `MaxRetries=4` times (5 total attempts: `1s`, `2s`, `4s`, `8s`, capped at `30s`, with uniform jitter in `[0.5*delay, 1.0*delay]`) on `cloudidentity.ListMembers`, `cloudidentity.HasMember`, `discoveryengine.ListUserLicenses`, and `discoveryengine.BatchUpdateUserLicenses`. Non-retryable errors (`ErrInvalidMemberKey`, `ErrLicensesExhausted`, `ErrAPIUnauthorized`, `ErrAPINotFound`, context cancellation) return immediately with zero retries.
    *   **License Pool Exhaustion:** License pool exhaustion (`ErrLicensesExhausted`) is treated as a soft failure distinct from rate limiting (`ErrAPIRateLimited`). Exhaustion triggers a `licenseConfigsUsageStats.list` lookup, a 1-by-1 fallback retry, multi-pool spill, and a structured warning log — it does not abort the job.
    *   **Invalid Member Key (GC and Reconcile):** If `members.hasMember` returns HTTP 400 (`ErrInvalidMemberKey`) for a licensed user — indicating the stored email is malformed or otherwise unresolvable by the Admin API — the user is skipped with a `WARN` log entry (`problematic_username`). No revocation or move is issued and the job continues. This guards against typo'd emails entered via the Discovery Engine UI, which lacks input validation.
* **Structured Logging:**
    *   **Format:** All logs MUST be emitted in JSON format to stdout for automatic ingestion by Cloud Logging.
    *   **Library:** Use Go's standard `log/slog` library.
    *   **Fields:** Every log entry MUST include `severity`, `workflow` (`reconcile` | `joiner` | `garbage_collection`), and `message`.
    *   **Contextual Fields:** Include `group_id`, `sku_id`, and `duration_ms` where applicable.
    *   **PII Protection:** `user_email` and other personally identifiable information MUST NOT be logged. `group_id` is the primary identifier for reconciliation context.
* **Multi-Project Deployment:** A single job definition handles all configured projects. For customers with very large project portfolios, `CLOUD_RUN_TASK_COUNT` can be increased to shard the project list across parallel task instances (see section 4.2).
* **Automation:** All components should be deployable with example gCloud commands provided in this repository.
