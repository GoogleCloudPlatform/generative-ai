# Gemini Enterprise Group Licensing

A Cloud Run Job that automates Gemini Enterprise license lifecycle management through scheduled batch reconciliation. It bridges the gap between Google Cloud Identity group membership and Discovery Engine license assignment, providing group-based SKU mapping, automatic provisioning, and stale-license cleanup.

**Authors: [Matt Williams](https://github.com/williamsmt), [Charles He](https://github.com/googlecharles)**

## How it works

A single container image supports a unified `reconcile` Cloud Run Job (recommended) as well as the legacy `joiner` and `garbage_collection` job pair, each triggered by Cloud Scheduler:

| Job | `JOB_TYPE` | Schedule | Description |
|---|---|---|---|
| `gemini-box-office-reconcile` | `reconcile` | Every 6 hours | Unified reconciliation per project and location: revokes stale/unentitled licenses, applies tier downgrades and upgrades, and grants missing licenses to active members without rewriting already-correct licenses or re-granting stale users. |
| `gemini-box-office-joiner` | `joiner` | Daily (24hr) | Legacy workflow: pages through all configured group members and grants missing licenses. If a user belongs to multiple SKU-mapped groups, the highest-precedence SKU wins. |
| `gemini-box-office-gc` | `garbage_collection` | Every 6 hours | Legacy workflow: pages through all licensed users and revokes licenses from users who are stale (no login within the configured threshold) or no longer a member of any entitled group. |

## Environment variables

| Variable | Description | Default |
|---|---|---|
| `JOB_TYPE` | Selects the workflow to run (`reconcile`, `joiner`, or `garbage_collection`). Required. | — |
| `DRY_RUN` | When `true`, the full evaluation runs but no write API calls are made. Can be overridden per execution via the Cloud Scheduler request body. | `false` |
| `DIRECT_LAW` | When `true`, enables direct_law mode for matching licenses by admin-specified `subscription_id`. | `false` |
| `GC_SKIP_GROUP_EVAL` | When `true`, the Garbage Collection job will skip group membership evaluation for currently licensed users. Users will be revoked solely based on license staleness. Only applicable to `garbage_collection` (ignored by `reconcile`). | `false` |
| `GC_GROUP_CACHING_MODE` | When `true`, the Garbage Collection job pre-fetches and caches group members in memory, optimizing membership checks at scale. Only applicable to `garbage_collection` (ignored by `reconcile`, which always caches groups). | `false` |
| `CLOUD_RUN_TASK_INDEX` | Injected by Cloud Run. 0-based index of this task instance. | `0` |
| `CLOUD_RUN_TASK_COUNT` | Injected by Cloud Run. Total number of concurrent task instances. | `1` |

## SKU names and precedence

The current list of Gemini Enterprise subscription tier SKUs is [here](https://docs.cloud.google.com/gemini/enterprise/docs/reference/rest/v1beta/SubscriptionTier).

When a user qualifies for multiple SKUs, the highest-ranked one is assigned:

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

## Configuration

Configuration is stored in **Google Cloud Secret Manager** and mounted as a file volume into the job at `/run/secrets/entitlements.json`.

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

| Field | Description |
|---|---|
| `billing_account_id` | The Google Cloud billing account ID associated with the managed projects. Required. |
| `projects` | Map of Google Cloud project ID → list of entitlement entries (one per SKU/location combination). |
| `projects[].subscription_tier` | The Gemini SKU for this entry. See **SKU precedence** below for all valid values. |
| `projects[].location` | Geographic region for license management. Must be one of: `global`, `us`, `eu`. |
| `projects[].groups` | List of Google Group email addresses whose members are entitled to this SKU. |
| `settings.staleness_threshold_days` | Users inactive beyond this many days are revoked. Set to `0` (or omit) to disable staleness checking — only entitlement is evaluated. |

Multiple projects can be managed from a single job by adding additional entries under `projects`. For very large project portfolios, set `--tasks N` on the job execution to shard the project list across N parallel task instances.

## IAM, OAuth, API requirements

The job's service account requires the following:

**IAM roles:**
- `roles/discoveryengine.admin` — list and update user licenses
- `roles/cloudidentity.groups.viewer` — list group members and verify membership
- `roles/secretmanager.secretAccessor` — read the mounted configuration secret
- `roles/billing.viewer` — read the purchased Gemini Enterprise subscription configurations
- `roles/run.builder` - (Optional) When using Cloud Build to build the artifacts
- `roles/storage.admin` - (Optional) When using Cloud Build, to upload source code and stage the build
- `roles/artifactregistry.createOnPushWriter` - (Optional) When using Cloud Build, to push the built artifact to Artifact Registry
- `roles/logging.logWriter` - (Optional) When using Cloud Build, to write build logs

**OAuth scopes:**
- `https://www.googleapis.com/auth/cloud-platform`
- `https://www.googleapis.com/auth/admin.directory.group.member.readonly`

**API requirements:**
- Discovery Engine API (Google Cloud)
- Resource Manager API (Google Cloud)
- Admin SDK API (Cloud Identity / Workspace)
- Cloud Run Admin API (Optional)
- Cloud Build API (Optional)
- Compute Engine API (Optional)
- Secret Manager API (Optional)
- Cloud Scheduler API (Optional)

The job uses **Application Default Credentials**. No service account key files are required.

**Trigger authorization:** The Cloud Scheduler service account must be granted `roles/run.invoker` on each Cloud Run Job resource.

## Project structure

```
cmd/job/             # Job entry point
internal/
  adapters/
    cloudidentity/   # Cloud Identity Admin API adapter
    discoveryengine/ # Discovery Engine API adapter
    resourcemanager/ # Cloud Resource Manager API adapter
    retry/           # Stdlib exponential backoff + jitter helper for transient 429/5xx errors
  config/            # Config loading and validation (entitlement config + job settings)
  middleware/        # Structured logging middleware
  models/            # Domain types, DTOs, errors, constants, enums
  ports/             # Interface definitions (IdpClient, GeminiClient, ResourceManagerClient)
  services/          # Business logic (ReconcileService, JoinerService, GCService)
docs/
  PRD.md             # Product requirements
  TDD.md             # Technical design document
Dockerfile           # Multi-stage build → distroless runtime image
```

## Building

```bash
docker build -t gemini-box-office:latest .
```

## Running tests

```bash
go test ./...
```

All tests are unit tests and require no external services or credentials.

## Deploying to Cloud Run as Job

An example single-command to build and deploy as a job on Cloud Run is below. For more information on creating Cloud Run jobs, reference documentation [here](https://docs.cloud.google.com/run/docs/create-jobs).
```bash
gcloud run jobs deploy [name_of_job] \
  --source . \
  --region [desired_cloud_run_region] \
  --update-secrets=/run/secrets/entitlements.json=[name_of_secret_in_secret_manager]:latest \
  --set-env-vars JOB_TYPE=[reconcile_joiner_or_garbage_collection],DRY_RUN=false \
  --service-account [desired_service_account_email_address]
```

## Building the container with Cloud Build, saving to Artifact Registry, and deploying as Cloud Run Job

To build the container image and save it to Artifact Registry for deployment later, reference the following example build command. For more information on Cloud Build, reference documentation [here](https://docs.cloud.google.com/build/docs/overview).
```bash
gcloud builds submit . \
  --tag [desired_gcp_region]-docker.pkg.dev/[gcp_project_id]/[artifact_registry_repository]/[artifact_registry_package_name]:latest \
  --service-account=projects/[gcp_project_id]/serviceAccounts/[desired_build_service_account_email_address] \
  --default-buckets-behavior=regional-user-owned-bucket \
  --region=[desired_gcp_region]
```

Once build is completed successfully, deploy as Cloud Run Job using the built image from Artifact Registry.

```bash
gcloud run jobs deploy [name_of_job] \
  --image [desired_gcp_region]-docker.pkg.dev/[gcp_project_id]/[artifact_registry_repository]/[artifact_registry_package_name]:latest \
  --region [desired_cloud_run_region] \
  --update-secrets=/run/secrets/entitlements.json=[name_of_secret_in_secret_manager]:latest \
  --set-env-vars JOB_TYPE=[reconcile_joiner_or_garbage_collection],DRY_RUN=false \
  --service-account [desired_service_account_email_address]
```

## Job output

On completion the job exits `0` (success) or `1` (failure). Results are emitted as structured JSON log entries to stdout and ingested automatically by Cloud Logging:

```json
{"time":"...","severity":"INFO","workflow":"reconcile","task_index":0,"msg":"reconcile workflow complete","duration_ms":12450,"licenses_granted":18,"licenses_soft_failed":0,"groups_processed":5,"licenses_revoked":12,"licenses_revoked_stale":9,"licenses_revoked_unentitled":3,"licenses_regranted_while_stale":0,"users_evaluated":500,"licenses_downgraded":4,"licenses_upgraded":7,"licenses_held_back_stale":6,"licenses_unchanged":477,"dry_run":false,"direct_law_mode":false}
```

### Reconcile counts and warnings

**Count definitions (`reconcile`):**

- `licenses_granted`: new licenses granted to entitled users without an assigned license (step 5).
- `licenses_downgraded`: assigned licenses moved to a lower-priority tier (step 3).
- `licenses_upgraded`: assigned licenses moved to a higher-priority tier or from an unmanaged pool (step 4).
- `licenses_granted_<tier>` (emitted per project on `"project processed"`): all successful `GRANT` updates targeting `<tier>`, including tier moves. A project's `licenses_granted_<tier>` fields add up to `licenses_granted` + `licenses_downgraded` + `licenses_upgraded`.
- `licenses_revoked`: total revocations (`licenses_revoked_stale` + `licenses_revoked_unentitled`).
- `licenses_held_back_stale`: entitled users without an assigned license whose existing record is stale, held back until they attempt to sign in again.
- `licenses_unchanged`: `ASSIGNED` licenses left untouched (already correct, cache-miss users confirmed on their held tier, non-members on unmanaged pools, cancelled downgrades, and users whose `HasMember` match landed on a configured tier with no active pool).
- `licenses_soft_failed`: grants or moves that could not be seated after all pools for the target key were exhausted.

**Operational warnings (`reconcile`):**

- **External modification detected (`WARN`, once per project when `licenses_regranted_while_stale > 0`):**
  ```json
  {"time":"...","severity":"WARN","workflow":"reconcile","task_index":0,"msg":"Another system or admin is editing license assignments; therefore, Reconcile's system behavior may deviate from documentation or expectations","project_id":"customer-project-alpha","licenses_regranted_while_stale":3}
  ```
  - **What it means:** At least one stale license had an `updateTime` later than when the user became stale, indicating something other than `reconcile` is assigning or editing licenses.
  - **What to check:** Legacy `joiner` or `garbage_collection` Cloud Run Jobs still scheduled for the same projects, manual edits in the Google Cloud Console, and any other automation scripts.

- **Tier without a pool (`WARN`, once per key per location):**
  ```json
  {"time":"...","severity":"WARN","workflow":"reconcile","task_index":0,"msg":"configured tier has no license pool; leaving matching licenses unchanged","project_id":"customer-project-alpha","location":"global","subscription_tier":"SUBSCRIPTION_TIER_FRONTLINE_WORKER","subscription_id":""}
  ```
  - **What it means:** A `HasMember` fallback check matched a configured tier that has no active license pool in the billing account index for that project and location, so matching licenses were left unchanged (`licenses_unchanged`).
  - **What to fix:** Verify the `entitlements.json` entry (subscription tier, subscription ID, and location) or check the billing account subscription's license distribution to that project.

```json
{"time":"...","level":"INFO","workflow":"joiner","task_index":0,"msg":"joiner workflow complete","duration_ms":4821,"licenses_granted":42,"licenses_soft_failed":0,"groups_processed":5,"dry_run":false}
```

If the license pool for a SKU is exhausted mid-run, a warning is emitted per exhausted pool and the job continues:

```json
{"time":"...","level":"WARN","workflow":"joiner","task_index":0,"msg":"license pool exhausted, soft-failing remaining users","project_id":"customer-project-alpha","license_config_path":"projects/123/locations/global/licenseConfigs/ent-config","available":3,"soft_failed":17}
```

If the billing account has multiple active subscriptions for the same SKU, users who could not be seated in one pool are automatically carried forward to the next. A warning fires for each exhausted pool, but the `licenses_soft_failed` count in the final summary reflects only users who remained unseated after all pools for that SKU were tried.

```json
{"time":"...","level":"INFO","workflow":"garbage_collection","task_index":0,"msg":"garbage collection workflow complete","duration_ms":9134,"licenses_revoked":12,"users_evaluated":500,"dry_run":false}
```

## Logging

All log output is structured JSON emitted to stdout for automatic ingestion by Cloud Logging. Every entry includes `workflow` and `task_index` fields. PII (user email addresses) is never logged.
