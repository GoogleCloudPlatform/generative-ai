# Gemini Enterprise Demo Generator

> **Disclaimer:** This is not an officially supported Google product. This open-source solution is intended to enhance the Google customer experience. Support and/or new releases are handled on a best-effort basis.

## What is the Gemini Enterprise Demo Generator?

The **Gemini Enterprise Demo Generator** is a low-code web application built on Google Apps Script (GAS) that instantly synthesizes fully functional, domain-specific custom demo environments for **Gemini Enterprise**. By inputting your client's unique business challenges, the tool dynamically provisions datasets, an AI agent with MCP toolsets, and a real-time operations dashboard — all tailored to their business workflow.

### 💡 Business Value
- **Hyper-Fast Pre-Sales**: Prepare hyper-personalized demonstrations within minutes instead of weeks.
- **Reality-Grounded Demos**: The tool provisions actual BigQuery analytics, Google Maps grounding, and Firestore persistence databases for a raw, living demo experience.

### ⚙️ Technical Features
- **Triple-Agent Autonomous Architecture**: Features a multi-agent execution framework with **Gemini 4 Hydrogen** by default. Consists of a coordinator (`root_agent`) for chat, simple retrieval, and A2UI card rendering; an analytical sub-agent (`deep_analysis_agent`) for complex inline calculations; and a standalone background worker (`background_agent`) run asynchronously for long-running background tasks and recurring cron scheduled tasks. Models are configurable via `--model-analysis-agent` and `--model-root-agent` CLI flags.
- **Autonomous Workflow Pipelines & Guardrails**: Incorporates advanced background pipelines for both workflow-based operations (`SCAN -> ANALYZE -> PLAN -> EXECUTE -> VERIFY -> REPORT` with human-in-the-loop escalations) and deep analytical tasks. All background tasks are protected by an **Anti-Shallow Guard** self-check to ensure rigorous statistical results and extensive data tool coverage.
- **MCP Server Catalog**: A curated catalog of pre-configured MCP servers (Government & Legal, Finance, Social, Japan-Specific, Environment & Weather, Google Official) with one-click add, recipe bundles, and custom URL import.
- **A2UI v0.9 + Material Catalog**: Streams interactive dashboards, data tables, Vega-Lite charts, side-panel canvases, and confirmation cards using the A2UI SDK (`a2ui-agent-sdk`) on **A2UI v0.9** with the Gemini Enterprise **composite catalog** (`Material*` components plus `Canvas`, `VegaChart`, `GcbpTable`), delivered via `<a2ui-json>` tags in model responses. Integrates rich Welcome Card onboarding and step-by-step Workflow Execution Plan patterns.
- **A2A Protocol Server**: The synthesized agent runs as a FastAPI-based A2A server on Cloud Run, compatible with Gemini Enterprise agent registration, and features a standalone `/execute_task` worker for background processing.
- **Real-Time Persistence Layer**: The agent modifies Firestore via MCP, and a synthesized **Data Viewer** dashboard (Flask on Cloud Run Functions Gen2) watches Firestore collections and updates in real-time.
- **Automated Cloud Run Deployment**: Containerized deployment to Cloud Run (with `--min-instances 0` to control standby costs) and automated Discovery Engine registration for Gemini Enterprise compatibility.
- **Custom & Managed MCP Import**: Import third-party MCP servers from GitHub (bridged via `supergateway` stdio→StreamableHTTP), pick a managed remote server from the catalog (Slack, Notion), or paste **any** remote MCP URL (`https://mcp.yourservice.com/mcp`). The generator probes the endpoint, detects its auth mode from RFC 9728 / RFC 8414 metadata, and — where the server supports dynamic client registration (RFC 7591) — registers an OAuth client and runs the PKCE authorization for you, with no app to create by hand.
- **Image Generation**: Built-in `generate_image` tool produces professional infographics and business summary visuals via `gemini-nano-banana-3`.
- **Interactive Dashboards**: The agent can dynamically author and publish complete, interactive HTML dashboards (featuring responsive sorting tables, search filtering, Chart.js graphs, light/dark themes, and pure-JS tabs) via the `publish_dashboard` tool, hosted securely on Cloud Storage via signed URLs.
- **Context Caching**: Gemini 4 models use automatic durable implicit caching (prefixes of 4,096+ tokens); `ContextCacheConfig` explicit caching is automatically enabled only for earlier models such as `gemini-3.8-flash`.
- **Google Workspace MCP**: Optional integration with Gmail, Drive, Calendar, and People MCP servers via OAuth token passthrough.
- **Managed Autonomous Agent (Antigravity)**: Optionally provisions a Pre-GA **Managed Agents API** agent (Antigravity harness) the demo agent can delegate long-horizon autonomous tasks to — live web research, code execution in a cloud sandbox, and professional deliverables (presentation decks, documents, PDFs, and web reports) crafted with mounted **SKILL.md** packs, with live progress streamed into the chat. Enabled by default; provisioning adds ~10 minutes (hidden behind the rest of the setup) and requires only the Vertex AI Agent Platform API — no allowlist.
- **Workspace Authorization (No MCP)**: A lightweight alternative to Workspace MCP that adds Google sign-in for the demo user without any Developer-Preview allowlist. Combined with the Managed Agent, deliverables are saved to the user's Drive as native Google Slides / Docs / Sheets, and the autonomous agent acts on Gmail / Chat / Calendar via the open-source [Workspace CLI (gws)](https://github.com/googleworkspace/cli) inside its sandbox.
- **Customer Domain Research**: Gemini-powered company research via Google Search grounding — automatically identifies business challenges and agent-automatable workflows from a customer's domain. The output language is detected from the company itself, or you can pick one from the selector next to the domain box; **Other language...** takes any language you type.
- **Target Persona Selector**: Pick the demo's primary user (or describe a custom role) in the wizard — the selected persona becomes the protagonist of the generated scenario, demo guide, and agent instruction, keeping every step framed around that role's real workflow.
- **Cross-Department Scenario Fabric**: Generated demos model realistic organizational hand-offs — records carry `current_department` / `next_department` fields plus an append-only audit-trail history, the agent narrates department-boundary transitions, and the Data Viewer surfaces the process stage as a badge. Quantitative grounding derived from domain research keeps the synthetic numbers business-plausible, and a coverage self-check warns when the demo guide fails to showcase a requested capability. Disable everything at once with the `DISABLE_CROSSORG_PACK` Script Property.
- **Model Transparency**: Real-time model name announcement in the streaming response accordion for runtime visibility.
- **Premium Live Architecture Dashboard**: Displays a high-fidelity interactive target architecture diagram SVG during the synthesis step with active pulsing and success glowing states across BigQuery, Gemini Agent, and Cloud Run nodes. Features an animated Dynamic Tips Carousel rotating every 12 seconds, a real-time Elapsed Timer, and an Automatic Retry Mechanism (up to 2 retries) for Apps Script generation robustness.

---

## Table of Contents

- [What is the Gemini Enterprise Demo Generator?](#what-is-the-gemini-enterprise-demo-generator)
- [1. Prerequisites](#1-prerequisites)
- [2. Repository Setup](#2-repository-setup)
- [3. Apps Script Project Setup](#3-apps-script-project-setup)
- [4. Deploying Code to Apps Script](#4-deploying-code-to-apps-script)
- [5. Google Cloud Project Setup](#5-google-cloud-project-setup)
- [6. Prepare the Usage Log Spreadsheet](#6-prepare-the-usage-log-spreadsheet)
- [7. Script Properties (Zero Hardcoding)](#7-script-properties-zero-hardcoding)
- [8. Manual API Authorization (Required Once)](#8-manual-api-authorization-required-once)
- [9. Web App Deployment](#9-web-app-deployment)
- [10. How the Generated Demo Works](#10-how-the-generated-demo-works)
- [11. Project Structure](#11-project-structure)
- [12. Cleanup](#12-cleanup)
- [13. Guided Walkthrough & Tutorial](#13-guided-walkthrough--tutorial)
- [14. System Architecture](#14-system-architecture)
- [15. Agent Skill (Deploy from a Coding Agent)](#15-agent-skill-deploy-from-a-coding-agent)

---

## 1. Prerequisites

- [Node.js](https://nodejs.org/) installed
- [Clasp](https://github.com/google/clasp) installed globally (`npm install -g @google/clasp`)
- A Google Cloud Project with **Billing enabled**
- The following **Google Cloud APIs** enabled on your project:
  - Vertex AI Agent Platform API (`aiplatform.googleapis.com`)
  - BigQuery API (`bigquery.googleapis.com`)
  - Google Drive API (`drive.googleapis.com`)
  - Sheets API (`sheets.googleapis.com`)
  - Maps Platform APIs (Places, Geocoding, Routes)

---

## 2. Repository Setup

1. Clone the repository and navigate to the project directory:
   ```bash
   git clone https://github.com/GoogleCloudPlatform/generative-ai.git
   cd generative-ai/search/gemini-enterprise/ge-demo-generator
   ```

2. Authenticate with Clasp (if not already):
   ```bash
   clasp login
   ```

---

## 3. Apps Script Project Setup

1. Create a new Google Apps Script project at [script.google.com](https://script.google.com).
2. Find the **Script ID**:
   - Open the Apps Script editor → **Project Settings** (Gear Icon) → **IDs** → copy the **Script ID**.
3. Create a **`.clasp.json`** file in the project root (`search/gemini-enterprise/ge-demo-generator/` — **do not** create this inside the `app/` directory):
   ```json
   {"scriptId": "YOUR_SCRIPT_ID", "rootDir": "app"}
   ```
   > **Important**: Keep your terminal in the project root (`search/gemini-enterprise/ge-demo-generator/`). Do not `cd app`. Clasp reads `.clasp.json` from the current directory and deploys the contents of the `app/` folder specified by `"rootDir": "app"`.

---

## 4. Deploying Code to Apps Script

### Prerequisites

| Prerequisite | How to verify / install |
|---|---|
| **Node.js** | `node -v` — install from [nodejs.org](https://nodejs.org/) if missing |
| **Clasp CLI** | `clasp -v` — install with `npm install -g @google/clasp` if missing |
| **Clasp Login** | Run `clasp login` to authenticate with your Google account (required once) |
| **`.clasp.json`** | Must exist in the project root with your Script ID (see Step 3 above) |

### Push / Pull Commands

With the `.clasp.json` in place at the project root, verify the tracked files and use standard `clasp` commands:

```bash
# Check tracked files (should list 4 files: appsscript.json, Code.gs, index.html, SetupError.html)
clasp status

# Push local code to the Apps Script project
clasp push

# Pull latest code from the Apps Script project
clasp pull

# Open the Apps Script editor in your browser
clasp open-script
```

### Files Deployed to Apps Script

Since we declared `"rootDir": "app"` in `.clasp.json`, only files inside the `app/` directory are pushed. The deployed files are:
- `appsscript.json` — Manifest (scopes, services, webapp config)
- `Code.gs` — Backend logic
- `index.html` — Frontend SPA
- `SetupError.html` — Configuration error page

### Automating Deployments (deploy.sh)

If you have already created a web app deployment in Apps Script, you can bypass the manual versioning UI steps and automate pushing code and updating your active deployment in one step using the `deploy.sh` script:

```bash
DEPLOYMENT_ID="YOUR_WEB_APP_DEPLOYMENT_ID" bash deploy.sh
```

This script will:
1. Extract the `APP_VERSION` from `app/Code.gs`.
2. Push your latest local code via Clasp.
3. Create a new version in Apps Script described by the version string.
4. Update your active web app deployment to point directly to this newly created version.

---

## 5. Google Cloud Project Setup

### 5.1 Link Apps Script to Your Google Cloud Project

1. In the Apps Script editor, go to **Project Settings** (Gear Icon).
2. Under **Google Cloud Platform Project**, click **Change project**.
3. Enter your Google Cloud **Project Number** (not Project ID) and click **Set project**.

### 5.2 Enable Advanced Services

The `appsscript.json` manifest declares two Advanced Services that must be enabled:

| Service | Purpose |
|---|---|
| **BigQuery** (v2) | Used to verify public dataset tables during data generation |
| **Sheets** (v4) | Used to insert People Smart Chips in the usage log spreadsheet |

These are already declared in `appsscript.json` and will be auto-enabled when the script is first authorized.

---

## 6. Prepare the Usage Log Spreadsheet

1. Create a new Google Spreadsheet (or use an existing one).
2. Create a sheet named **`Usage_Logs`** with the following header row:

   | Timestamp | User Email | User Goal | AI Summary | Dataset ID | MCP Servers | Generation Time (s) |
   |---|---|---|---|---|---|---|

   > **Note**: The headers are automatically synced on each log write by `ensureLogSheetHeaders()`. You only need to create the sheet — the function will overwrite row 1 with the correct headers.

3. Copy the spreadsheet URL — you will set it as the `LOG_SHEET_URL` Script Property in the next section.

---

## 7. Script Properties (Zero Hardcoding)

This codebase contains **no hardcoded parameters**. All configuration is managed via **Script Properties**.

A complete setup is **two properties**: `PROJECT_ID` and `LOG_SHEET_URL`. Everything in §7.2 has a working default and should be left unset.

### 7.1 Mandatory Properties

| Property | Description |
|---|---|
| `PROJECT_ID` | Your Google Cloud Project ID (e.g., `my-project-123`) |
| `LOG_SHEET_URL` | Full URL of the Google Spreadsheet for usage logging. Must contain a sheet named `Usage_Logs`. |

> **Important**: Both properties are checked at startup. If any are missing, the app displays a `SetupError.html` page with instructions instead of the main UI.

### 7.2 Optional Properties

**You do not need to set any of these.** Every property below has a working default, and leaving it unset is the supported configuration — it is what a normal deployment looks like. Set one only when you specifically want the behaviour it describes, and remove it again once you no longer do.

**Tuning** — occasionally useful in a normal deployment:

| Property | Default | Description |
|---|---|---|
| `LOCATION` | `global` | Vertex AI Agent Platform API location (e.g., `us-central1`, `global`) |
| `MODEL` | `gemini-4-hydrogen` | Gemini model name for data generation |
| `GITHUB_TOKEN` | (unset) | GitHub personal access token used for GitHub API calls when importing custom MCP servers from a repository URL. Only needed for private repos or to avoid unauthenticated rate limits |

**Development and administration** — for working on this sample, not for running it. If you are deploying the app to give demos, skip these entirely:

| Property | Default | Description |
|---|---|---|
| `TEMPLATE_REPO` | this repository | Git **clone** URL (ending in `.git`) the generated setup script fetches `agent_template/` from at run time — see the note below |
| `TEMPLATE_REF` | `main` | Branch, tag, or commit SHA of the agent template. A branch/tag is resolved to a concrete commit SHA at script-generation time (each generated script is pinned to that SHA); set a 40-hex SHA to hard-pin |
| `TEMPLATE_SUBDIR` | `search/gemini-enterprise/ge-demo-generator/agent_template` | Repo path of the template directory |
| `DISABLE_CROSSORG_PACK` | (unset) | Set to `1` to disable every cross-departmental prompt insertion (persona anchor, cross-department scenario fabric, process-state rules) at once — an admin rollback lever, not a user-facing option |

> **Note**: The three `TEMPLATE_*` properties override the defaults baked into
> `Code.gs`. Setting them lets a deployed app switch template sources (for
> example to a fork during development, or to this repository's latest release
> commit) without redeploying the Apps Script code.

`TEMPLATE_REPO` is a git **clone** URL — the string you would hand to
`git clone`, ending in `.git`. Browsing to `agent_template/` on github.com
gives you a different kind of URL: it contains `/tree/`, it already includes
the path that belongs in `TEMPLATE_SUBDIR`, and git cannot fetch from it. An
app configured that way still generates scripts, but they fail with
`repository ... not found` for whoever runs them. A complete, correct set:

```text
TEMPLATE_REPO    https://github.com/GoogleCloudPlatform/generative-ai.git
TEMPLATE_REF     main
TEMPLATE_SUBDIR  search/gemini-enterprise/ge-demo-generator/agent_template
```

### 7.3 Setting Properties

**Option A: Via Script Editor (Recommended for first-time setup)**

1. Open the Apps Script editor.
2. Find the `initializeProject` function.
3. Run it with your values:
   ```javascript
   initializeProject('your-project-id', 'https://docs.google.com/spreadsheets/d/xxx/edit');
   ```

**Option B: Via Project Settings UI**

1. Open the Apps Script editor.
2. Go to **Project Settings** (Gear Icon).
3. Scroll to **Script Properties**.
4. Add each property manually.

---

## 8. Manual API Authorization (Required Once)

Even with correct scopes in `appsscript.json`, you **must** manually authorize the script to access your data.

1. In the Apps Script editor, select the **`forceAuthorize`** function from the function dropdown.
2. Click **Run** (▶️).
3. A "Review Permissions" popup will appear. Follow the prompts to authorize access.
   - You may need to click **"Advanced" → "Go to [project name] (unsafe)"** if prompted with an "unverified app" warning.

> **Note**: The `forceAuthorize` function explicitly triggers authorization for Drive and Spreadsheet scopes by performing a safe read/write test.

---

## 9. Web App Deployment

1. In the Apps Script editor, click **Deploy > New Deployment**.
2. Click the gear icon next to "Select type" and choose **Web App**.
3. Configure:
   - **Description**: e.g., `Gemini Enterprise Demo Generator v1`
   - **Execute as**: `User accessing the web app`
   - **Who has access**: `Anyone` (or restrict as needed)
4. Click **Deploy**.
5. Copy the Web App URL — this is the URL your users will visit.

---

## 10. How the Generated Demo Works

When a user generates a demo through the web UI, the tool:

1. **Plans & Generates** synthetic business data (BigQuery tables, Firestore documents) using Gemini.
2. **Produces a Setup Script** (`setup-demo-xxx.sh`) that the user runs in **Cloud Shell**.
3. The setup script:
   - Creates a BigQuery dataset and loads CSV data
   - Provisions Firestore with operational documents
   - Deploys a **Data Viewer** web app (Flask on Cloud Run Functions Gen2)
   - Scaffolds an ADK agent project with MCP toolsets, A2UI support, and an A2A FastAPI server exposing a chat agent (`root_agent` and `deep_analysis_agent` sub-agent) and a background worker (`background_agent` via `/execute_task` runner)
   - Defaults to **Gemini 4 Hydrogen** for all three agents, with support for model override via `--model-analysis-agent` and `--model-root-agent` CLI flags
   - Automatically builds a container image and deploys the Agent FastAPI server to **Cloud Run** (with `--min-instances 0` to control standby costs).
   - Provisions IAM bindings and environment configurations automatically.
   - Discovers any existing Gemini Enterprise Apps in your project and registers the newly deployed Cloud Run agent automatically.
   - When the **Managed Agent** option is enabled (default), provisions a Managed Agents API agent in two phases (creation is started early and awaited after deployment, hiding the ~8–10 min wait), uploads the deliverable craft skills from the fetched template to the dashboards bucket, and warms up the sandbox environment (pre-installing the deliverable toolchain and the Workspace CLI). The sandbox environment auto-expires after ~7 idle days; the agent re-provisions a fresh one on the next delegation.

For a detailed walkthrough, see [Section 13: Guided Walkthrough & Tutorial](#13-guided-walkthrough--tutorial).

---

## 11. Project Structure

```
ge-demo-generator/
├── app/
│   ├── appsscript.json      # Apps Script manifest (scopes, services, webapp)
│   ├── Code.gs              # Backend: data generation, setup script synthesis
│   ├── index.html           # Frontend: SPA with demo wizard UI + MCP catalog
│   ├── SetupError.html      # Error page shown when Script Properties are missing
│   └── package.json         # NPM script hooks
├── agent_template/          # Static agent runtime files (fetched by the setup
│   ├── adk_agent/           #  script at run time from a pinned repo ref):
│   │   └── app/             #  agent.py, tools.py, fast_api_app.py,
│   │       └── examples/    #  part_converters.py, A2UI example JSONs
│   ├── managed_agent/       #  Managed Agent provisioning helpers
│   ├── demo_skills/         #  Deliverable craft skills (SKILL.md packs)
│   └── viewer_app/          #  Data viewer (main.py + requirements.txt)
├── .clasp.json              # (git-ignored) Your Script ID config
├── AGENTS.md                # AI agent development guide
├── deploy.sh                # Clasp deployment orchestrator script
├── validate_examples.py     # Validates agent_template JSON + Python files
├── check_deps.py            # Audits the PINNED_DEPS major caps (AGENTS.md 8)
├── skills/                  # (Section 15) The same generator as an Agent
│   └── ge-demo-generator/   #  Skill, for a coding agent instead of the
│       ├── SKILL.md         #  web app: the lifecycle it follows,
│       ├── references/      #  the reference material it reads, and
│       └── templates/       #  its own copy of the files it scaffolds
├── ge-demo-generator-lite/  # (Subproject) Gemini Enterprise Demo Generator
│                            #  Lite — Workspace demo-data generator for
│                            #  Gemini Enterprise editions without
│                            #  custom-agent support
│   ├── appsscript.json
│   ├── Code.gs
│   ├── index.html
│   ├── SetupError.html
│   └── README.md
└── README.md                # This file (contains all documentation)
```

---

## 12. Cleanup

Generated demos can be fully cleaned up by running the setup script with the `--cleanup` flag:

```bash
bash setup-demo-xxx.sh --cleanup
```

This removes:
- BigQuery dataset and tables
- Google Maps API key
- Cloud Run services (main agent + Data Viewer)
- Firestore collection documents
- Dashboards Google Cloud Storage (GCS) Bucket (and all uploaded dashboard HTML snapshots)
- Gemini Enterprise agent registration & authorization resource
- Secret Manager secrets (for custom MCP, Slack, and remote MCP OAuth tokens)
- Slack App notification (manual deletion at api.slack.com required)
- Remote MCP notification (dynamically registered OAuth clients cannot be deleted via API; revoke access in the vendor's connected-apps settings)
- Local directories and uv caches

---

## 13. Guided Walkthrough & Tutorial
 
Welcome! This tutorial will guide you through the setup and execution of your synthesized Gemini Enterprise agent demo.
 
### 13.1 Prerequisites
 
Before we begin, ensure your Cloud Shell is targeting the correct project:
 
<walkthrough-test-code-block>
gcloud config set project {{project-id}}
</walkthrough-test-code-block>
 
---
 
### Step 1: Provision & Deploy the Demo Environment
 
The Demo Generator has synthesized a fully automated setup script for you. This script is responsible for:
- Provisioning the BigQuery dataset and loading synthetic data.
- Initializing the Firestore database with operational configurations.
- Creating the necessary IAM policies and service account roles.
- Building the container image and deploying the FastAPI Agent to **Cloud Run** in your project.
- Deploying the real-time **Data Viewer** dashboard to **Cloud Run Functions (Gen2)**.
- Attempting automatic registration of your agent inside **Gemini Enterprise**.
 
To run it:
1. Go back to the **ADK Agent Demo Generator** Web UI.
2. Under **Step 3: Deploy**, click the **Copy** button next to the **Setup Script**.
3. **Paste the command** into your Cloud Shell terminal window (at the bottom of your screen) and press **Enter**.
4. Confirm when prompted to verify the target Google Cloud project and proceed.
 
The deployment process will output status messages and logs. Once done, it will print **Quick Access Links** to your terminal.
 
---
 
### Step 2: Access the Chat Agent in Gemini Enterprise
 
If the setup script successfully registered the agent to an existing Gemini Enterprise App, it will print a direct console link:
 
1. Click the **Start Chatting in Gemini Enterprise** link printed at the end of the script output.
2. If manual registration is needed (because no Gemini Enterprise app was pre-configured), see [Step 5: Manual Agent Registration (If Needed)](#step-5-manual-agent-registration-if-needed).
3. Open the **Preview** panel in the Gemini Enterprise console and start interacting with your custom agent!
 
---
 
### Step 3: Access the Real-Time Data Viewer
 
If your demo setup includes database operations (like approving incidents or editing records), you can monitor updates in real time using the Data Viewer:
 
1. Locate the **Firestore Data Viewer** link printed in your terminal (under **Quick Access Links**).
2. Open this link in your browser. It points to a live Flask dashboard running as a Cloud Run Function.
3. Keep this tab open alongside your Gemini Enterprise chat window to witness the agent modifying database states in real time!
 
---
 
### Step 4: Try the Scenarios
 
Use the **Step 4: Run Live Demo** section in your Demo Generator Web UI for tailored prompts matching your business domain.
 
**Common Scenarios to Try:**
- **Analytical queries**: "Find all pending safety issues from last week using the BigQuery tool."
- **Maps grounding**: "Show where the incidents occurred on a map and estimate travel times."
- **State modification**: "Change the status of incident ID 104 to 'Under Investigation' and log our inspection notes." (Observe the Data Viewer update immediately!)
- **Complex workflows**: "Assign a nearby inspector to incident 104 and notify them."
 
---
 
### Step 5: Manual Agent Registration (If Needed)
 
If the setup script could not find an existing Gemini Enterprise App in your project, it will skip automatic registration. You can register the agent manually in the Google Cloud Console:
 
1. Go to the [Gemini Enterprise Console](https://console.cloud.google.com/gemini-enterprise/overview?project={{project-id}}).
2. Create or select an **App** (e.g., an Agent Engine/Discovery Engine app).
3. In the left-hand navigation pane, select **Agents**.
4. Click **Create Agent** / **Register Agent**.
5. Set the **Target URL** to your Cloud Run FastAPI app endpoint:
   `https://[YOUR_MAIN_AGENT_SERVICE_URL]/a2a/app`
   *(This URL is listed under **Quick Access Links** in your terminal).*
6. Fill in the agent name and description, select standard OAuth credentials if needed, and save.
7. Once saved, you can chat with the agent in the Preview panel.
 
---
 
### 13.2 Troubleshooting: Cloud Run Reliability
 
If your agent occasionally stops responding or feels slow in Cloud Run:
 
#### 1. Handling "Cold Starts"
Cloud Run may spin down instances after inactivity (cold starts). The first request after a break might take longer as it loads heavy libraries (like `pandas` or `scikit-learn`). 
- **Tip**: Sending the same prompt again usually works as the container is then "warm."
- **Solution**: For scaled usage, consider using a warmer service or reducing the number of heavy dependencies in your `requirements.txt`.
 
#### 2. BigQuery Token Lags
Retrieving fresh auth tokens for BigQuery can sometimes add latency.
- **Fix Applied**: Our generated `tools.py` now includes stability patches that cache tokens for 30 minutes to ensure smooth tool execution.
 
#### 3. Execution Timeouts
The default timeout for Cloud Run is 60 seconds. If your agent performs many sequential tool calls, it might hit this limit.
- **Optimization**: Use `gemini-4-hydrogen` (or `gemini-4-neon` for deeper reasoning) and keep tool queries efficient.
 
#### 4. Cloud Run Deployment Failures (Org Policies)
If the setup fails to provision the Data Viewer application or the main Agent service:
- **Cause**: Many enterprise Google Cloud Projects restrict unauthenticated endpoints via organization policies (like `constraints/iam.allowedPolicyMemberDomains`).
- **Mitigation**: The setup script is designed to print a warning and proceed even if the **Data Viewer** deployment fails due to ingress policies. The main agent will still be deployed; you can access its logs in the Google Cloud Run console.
 
#### 5. 403 Permission Denied on Tool Invocation
If sub-agents fail to modify Firestore or pull from BigQuery:
- **Action**: Ensure the default Cloud Run Compute Service Account (`[PROJECT_NUMBER]-compute@developer.gserviceaccount.com`) has been successfully provisioned with the following roles:
  - `roles/mcp.toolUser`
  - `roles/datastore.user` (For Firestore)
  - `roles/bigquery.dataViewer` & `roles/bigquery.jobUser`
  - `roles/aiplatform.user`
 
#### 6. Setup Appears to Hang at "Deploying Main Agent to Cloud Run via Source"
If the deploy step never returns, the container is almost certainly crashing at import and Cloud Run is retrying the startup probe forever — which produces no obvious error in the script output.
- **Cause**: a dependency changed its module layout in a new release. Every pip requirement is capped at the next major in `PINNED_DEPS` (`app/Code.gs`) precisely to prevent this, but a package can still break within a major.
- **Detection**: the Docker build runs `dep_smoke_test.py`, which resolves every third-party module and symbol the generated code imports and **fails the build** naming the offending one. Check the Cloud Build log for `FAIL: dependency import smoke test`; the `uv pip freeze` output printed just above it shows the versions actually installed.
- **Fix**: cap the offending package below the breaking release in `PINNED_DEPS` and re-run. `python3 check_deps.py` shows the current floor / cap / resolved / latest for every requirement. Note that a cap belongs below the last version that is known to *work*, which is not always the newest one the resolver can reach -- `a2a-sdk` is held at `<0.4.0` for exactly this reason.
- **Imported MCP servers**: cloned MCP server repos install their own dependencies into their own virtualenv inside the image, so a third-party requirement cannot reach the packages the agent imports from — a sidecar may hold `mcp` 2.x while the agent holds 1.x. If such an install fails, the **build stops and prints the reason**. It used to succeed quietly and produce an image whose MCP sidecar started but could not serve a tool call.
 
#### 7. Endless "The agent requires additional authorization" Prompt
If every message comes back with the Gemini Enterprise authorization card, you complete consent, and the very next turn asks again — with no error anywhere in the UI, in Cloud Run, or in the agent logs:
- **Cause**: Consent only validates the `client_id` and the redirect URI, so it succeeds even when the code-to-token exchange that Gemini Enterprise performs afterwards fails. The usual reason is a stored OAuth client secret that no longer matches the client (rotated or deleted). Because every demo in a project shares one OAuth client, this breaks **all** Workspace-authorization demos at once.
- **Detection**: The setup script now probes the token endpoint with a throwaway code before wiring the credentials into Gemini Enterprise. `invalid_grant` means the credentials are good (only the fake code was rejected); `invalid_client` means the secret is stale.
- **Fix**: Add a **new secret to the existing OAuth client** (the `client_id` and redirect URI stay valid) at `https://console.cloud.google.com/auth/clients`, then re-run the setup script — it prompts for the new secret, verifies it, stores it as a new Secret Manager version, and refreshes the authorization resource.
 
#### 8. "Research failed" with a 429 About Search as a Tool
If Customer Domain Research fails with `code: 429` and a message about "the maximum number of requests with search as tool you can make per day":
- **Cause**: the daily Google Search grounding cap is enforced **per project, per day**. On a project shared with other people, your own request count is irrelevant — the bucket is drained collectively, and it refills at midnight US/Pacific.
- **Fix**: point the `PROJECT_ID` Script Property at a project with its own quota, or wait for the reset. There is no Cloud Quotas entry for this limit to raise. The scenario box still works by hand in the meantime; research is not required to build a demo.
 
---
 
### 13.3 Cleanup
 
When you are done with the demo, see [Section 12: Cleanup](#12-cleanup) for instructions on removing all provisioned resources.
 
---
 
### Need Help?

The sections above cover the documentation, the system architecture, and the developer guide. If they do not answer your question, use the table below.

**Before you report a failing setup script:** the script prints the underlying error immediately _above_ the ❌ summary line. Those lines usually identify the cause on their own, so always include them.

| What you need | Where to go |
| --- | --- |
| A bug or a question about **this sample** | [Open an issue](https://github.com/GoogleCloudPlatform/generative-ai/issues/new?template=bug-report.yml) in this repository. Enter `AGENTS.md` in the **File Name** field so the issue is routed to the owner of this sample automatically, and prefix the title with `[ge-demo-generator]`. |
| A **Google Cloud product** problem (Gemini Enterprise, Cloud Run, BigQuery) | [Google Cloud Support](https://cloud.google.com/support). If you have a support contract, this is faster than GitHub. |
| An **Agent Platform API** defect | [Google Issue Tracker](https://issuetracker.google.com/issues/new?component=1130925) |

When you open an issue, please include:

- the `Version:` line printed at the end of the setup script (for example, `v11.45-public`)
- the agent-template ref the script printed (`📥 Fetching agent template (ref ...)`)
- the output of `git --version`
- whether you ran the script in **Cloud Shell**, which is the supported environment for the setup script

---

## 14. System Architecture

This document describes the system architecture of the Gemini Enterprise Demo Generator and the synthesized demo environments it produces.

---

### 14.1 Overview

The Gemini Enterprise Demo Generator is a low-code accelerator built on Google Apps Script that allows Customer Engineers to instantly synthesize fully functional AI agent demo environments for any business domain. It generates domain-specific datasets, an ADK-based agent with MCP toolsets, and a real-time operations dashboard — all provisioned into the user's own Google Cloud project.

The system is divided into two main parts: the **Generator Dashboard** (the Apps Script web app) and the **Synthesized Demo Environment** (the Google Cloud resources created by the setup script).

---

### 14.2 Generator Dashboard (Apps Script)

#### Frontend (`index.html`)

A Tailwind-based Single Page Application (~388 KB, ~7,000 lines) that provides:

- **Demo Wizard**: Step-by-step UI to input business requirements, configure options (row count, table count, public dataset enrichment), and generate the demo.
- **Customer Domain Research**: Gemini-powered company research via Google Search grounding — automatically identifies business challenges and agent-automatable workflows from a customer's domain. The output language is detected from the company itself, or you can pick one from the selector next to the domain box; **Other language...** takes any language you type.
- **Data Preview**: Inline data tables and ER diagrams for the generated datasets.
- **Premium Live Synthesis Progress Dashboard**: Displays a high-fidelity interactive Google Cloud target architecture blueprint SVG during synthesis. It shows the active pulsing/success glowing states across BigQuery, Gemini Agent, and Cloud Run nodes with flowing SVG stream lines. Includes a context-sensitive animated **Dynamic Tips Carousel** rotating every 12 seconds, a real-time **Elapsed Timer**, and an **Automatic Retry Mechanism** (up to 2 retries) for robust Apps Script code generation and parsing recovery. Exposes active model name (`generatorModel`) for transparency.
- **Setup Script Export**: One-click copy of the generated bash setup script for Cloud Shell.
- **Demo Guide**: Auto-generated demo prompts tailored to the synthesized domain.
- **History Sidebar**: Personal and community demo history with favorites, restore, and delete functionality. Includes a Community Activity Feed showing real-time usage.
- **MCP Server Catalog**: A curated catalog of pre-configured MCP servers organized by category (Government & Legal, Finance & Markets, Social & Communication, Japan-Specific, Environment & Weather, Google Official), with one-click add, recipe bundles, and search/filter. Includes both sidecar (GitHub-based) and remote managed servers (e.g., Slack).
- **MCP URL Import**: Import third-party MCP servers from any GitHub repository via Gemini-powered analysis.
- **System Instruction Editor**: Edit the agent's business and technical instructions post-generation.
- **Onboarding & Feature Notifications**: First-run onboarding modal and feature notification system for new capabilities.
- **Social Proof & Engagement**: Weekly activity badge in the header, all-time usage statistics inline, Community Activity Feed in the right sidebar, and post-generation share link CTA.

#### Backend (`Code.gs`)

A monolithic Google Apps Script file (~17.7k lines, ~952 KB) that contains:

| Module | Key Functions | Description |
|---|---|---|
| **Configuration** | `CONFIG`, `checkConfiguration` | Script Property-driven config; startup validation |
| **Web App Entry** | `doGet` | Serves `index.html` or `SetupError.html` based on config state |
| **Data Generation** | `generateDemo`, `planAndGenerateData`, `buildPlanningPrompt` | Orchestrates the full generation pipeline using Gemini |
| **Public Dataset Discovery** | `discoverPublicDataset`, `verifyAndResolveTable` | Uses Google Search grounding to find and verify real BigQuery public datasets |
| **Data Validation** | `validateGeneratedData`, `validateAndRepairValue` | Schema-aware validation and auto-repair of generated CSV data |
| **Setup Script Synthesis** | `generateSetupScript` | Generates the bash setup script: Cloud resource provisioning, a pinned fetch of `agent_template/` (static agent code), per-demo config emission (`.env`, `generated_instruction.md`, `mcp_config.json`), Dockerfile assembly, and deployment logic. The template source is pinned via `TEMPLATE_REPO` / `TEMPLATE_REF` / `TEMPLATE_SUBDIR` in `CONFIG` (Script-Properties overridable); update `TEMPLATE_REF` to the release commit SHA whenever `agent_template/` changes |
| **History & Persistence** | `logUsageToSheet`, `saveToDrive`, `restoreDemo`, `getPersonalHistory`, `getGlobalHistory` | Usage logging (Sheets), backup (Drive), and restore |
| **Usage Statistics** | `getUsageStats` | Aggregated usage data (total/weekly demos, unique users, locations, recent activity feed) from the `Usage_Logs` sheet |
| **Favorites & Deletion** | `toggleFavorite`, `deleteHistoryItem` | Per-user favorites and owner-only history deletion |
| **Vertex AI Agent Platform Utilities** | `callVertexAI`, `callVertexAIWithSearch`, `executeWithRetry` | API calls with retry logic and Google Search grounding |
| **Customer Domain Research** | `researchCompanyByDomain`, `mergeTemplateWithCompanyInfo` | Google Search-grounded company research, challenge identification, and workflow discovery |
| **MCP Import & Analysis** | `analyzeMcpRepository` | Analyzes GitHub repos via `gemini-3.5-flash-lite` and integrates custom MCP servers as co-located sidecars in the agent container |

#### Error Handling (`SetupError.html`)

A standalone HTML page displayed when mandatory Script Properties (`PROJECT_ID`, `LOG_SHEET_URL`, `BACKUP_FOLDER_ID`) are missing. Provides instructions for both the `initializeProject()` function and manual Script Properties setup.

---

### 14.3 Synthesized Demo Environment (Google Cloud)

When the user runs the generated setup script in Cloud Shell, the following architecture is provisioned:

#### Data Layer

```
┌─────────────────────────────────────────────────┐
│  BigQuery                                       │
│  ├── Dataset: demo_<domain>_<suffix>            │
│  │   ├── Table 1 (e.g., sales_transactions)     │
│  │   ├── Table 2 (e.g., product_inventory)      │
│  │   └── Table 3 (e.g., customer_segments)      │
│  └── (Optional) Public Dataset Reference        │
│       e.g., bigquery-public-data.noaa_gsod.*    │
├─────────────────────────────────────────────────┤
│  Firestore                                      │
│  └── Collection: demo-<domain>-<suffix>-data    │
│       ├── Document 1 (operational record)       │
│       ├── Document 2 ...                        │
│       └── Document N                            │
└─────────────────────────────────────────────────┘
```

#### Agent Architecture

The synthesized agent uses a **triple-agent/multi-agent autonomous execution** architecture to achieve high-depth operational execution alongside optimal latency and cost. The architecture features three specialized agent instances, all using **Gemini 4 Hydrogen** by default for fast response and high token efficiency:

```
┌──────────────────────────────────────────────────────────────┐
│  root_agent (LlmAgent — Coordinator)                         │
│  Model: gemini-4-hydrogen (AGENT_MODEL_LITE)                 │
│  Role: Chat coordinator, simple queries, A2UI card builder    │
│  Instruction: Generated system prompt + A2UI schema          │
│               + Background-First Routing Rules               │
│                                                              │
│  Tools (shared):                                             │
│  ├── BigQuery MCP (execute_sql, list_tables, ..)             │
│  ├── Maps MCP (search_places, compute_routes,..)             │
│  ├── Firestore MCP (get_document, update_doc,..)             │
│  ├── generate_image (custom Python function)                 │
│  ├── Slack MCP (optional managed remote)                     │
│  ├── Custom MCP (optional, user-imported)                    │
│  └── Workspace MCP (optional OAuth passthrough)              │
│                                                              │
│  ┌──────────────────────────────────────────────────────┐    │
│  │  deep_analysis_agent (LlmAgent — Analytical Sub)     │    │
│  │  Model: gemini-4-hydrogen (AGENT_MODEL)               │    │
│  │  Role: Complex inline multi-step reasoning            │    │
│  │  Tools: Same shared toolset                           │    │
│  │  Transfer: Returns to root_agent on completion        │    │
│  └──────────────────────────────────────────────────────┘    │
│                                                              │
│  Callbacks & Plugins:                                        │
│  ├── inject_image_callback & a2ui_metadata_callback          │
│  ├── ReflectAndRetryToolPlugin & LoggingPlugin               │
│  └── ContextCacheConfig (Gemini 3 only; implicit on Gemini 4)│
└──────────────────────────────────────────────────────────────┘

┌──────────────────────────────────────────────────────────────┐
│  background_agent (LlmAgent — Standalone Worker)              │
│  Model: gemini-4-hydrogen (AGENT_MODEL)                      │
│  Role: Autonomous background operations & deep analysis       │
│  Instruction: Main instruction + Pipeline guardrails         │
│               + Anti-Shallow Guard (no UI / no transfers)    │
│  Tools: Shared toolset (excluding background management tools)│
│  Triggered by: /execute_task (Cloud Tasks or async cron job) │
└──────────────────────────────────────────────────────────────┘
```

**Routing logic**: 
- **Conversation / Greetings / Simple Retrieval**: Handled directly by the `root_agent`.
- **Background-First Routing (Analytical Requests)**: For complex analytical tasks (e.g., requests requiring cross-table correlation or statistical modeling), the `root_agent` MUST propose running it as a background task **first** via A2UI suggestion chips ("Run in Background" vs. "Run Inline"). 
  - If the user chooses **Background**: `root_agent` calls `register_background_task` with a detailed, structured task prompt, launching the `background_agent` asynchronously.
  - If the user chooses **Inline**: `root_agent` transfers the request inline to the `deep_analysis_agent` for processing.
- **Workflow Execution Mode**: When the user starts a structured business workflow (e.g. from a Workflow Execution Plan card), the routing rules bypass inline transfer and directly register the workflow task for background execution.

**Task Pipelines & Guardrails (background_agent)**:
The `background_agent` operates in one of two highly structured pipelines based on task classification:
1. **Workflow Pipeline**: Processes operational updates systematically: `SCAN -> ANALYZE -> PLAN -> EXECUTE -> VERIFY -> REPORT`. Employs risk thresholds where low-risk tasks are executed automatically and high-risk tasks are flagged for human-in-the-loop approval.
2. **Analytical Pipeline**: Conducts deep statistical reviews: `DATA COLLECTION -> EXPLORATORY -> DEEP STATISTICAL -> CROSS-REFERENCE -> SYNTHESIS -> COMPREHENSIVE REPORT`.
3. **Anti-Shallow Guard**: A strict programmatic checklist requiring the background worker to query multiple sources, perform sandboxed Python execution for statistical verification, cite hard numbers, and list 3+ high-impact business recommendations before submitting.

**Model configurability**: The setup script accepts `--model-analysis-agent <name>` and `--model-root-agent <name>` CLI flags to override the default model assignments. The selected models are persisted to the `.env` file and read via `AGENT_MODEL` / `AGENT_MODEL_LITE` environment variables at runtime.

**Context caching**: On Gemini 4 models, automatic durable implicit caching applies to shared prompt prefixes of 4,096+ tokens (explicit caching is disabled). When an earlier model such as `gemini-3.8-flash` is configured, the `App` object enables `ContextCacheConfig` (`min_tokens=2048`, 1-hour TTL).

**Model transparency**: The FastAPI A2A server injects a `🧠 Model: <name>` status event into the streaming response the first time each agent processes a request, providing real-time visibility into which model is handling the interaction.

#### Image Generation

The `generate_image` tool uses `gemini-nano-banana-3` (on the `global` endpoint) to generate professional infographics and business summary visuals. Generated images are stored in the session state and automatically injected into the LLM response via the `inject_image_callback`. In Cloud Run deployments, images are uploaded to a GCS artifact bucket for rendering in Gemini Enterprise.

#### Interactive Dashboard (publish_dashboard)

The agent is equipped with the `publish_dashboard` tool to dynamically generate self-contained, clickable HTML reports when the user requests a dashboard or executive overview.
- **Formatting Guidelines**: Dashboards are styled using CSS variables (to support light/dark modes dynamically) and feature custom search boxes, sorting tables, tabbed navigation, and hover-enabled Chart.js visualization. Charts are wrapped in fixed-height wrappers with `maintainAspectRatio: false` to ensure responsive, screen-constrained rendering.
- **Hosting and Security**: The FastAPI app stores generated dashboard HTML objects in a dedicated non-public Cloud Storage bucket. Access is restricted using v4 signed URLs generated by the service account's `roles/iam.serviceAccountTokenCreator` permission, with link validity limited to 7 days.

#### A2A Server (FastAPI)

The agent is served via a **FastAPI application** (`fast_api_app.py`) that implements the A2A (Agent-to-Agent) protocol:

- **A2A JSON-RPC endpoint** at `/a2a/<app-name>` for receiving tasks from Gemini Enterprise or other A2A clients.
- **Agent Card** served at `/.well-known/agent.json` with A2UI extension capabilities.
- **A2UI Stream Parser**: The A2UI SDK's `A2uiStreamParser` handles incremental JSON healing, component-level yielding, and schema validation during response streaming.
- **Token Extraction Middleware**: Captures OAuth tokens from HTTP headers or request body for Workspace MCP authentication passthrough.
- **GCS Artifact Service**: Stores generated images in GCS for Gemini Enterprise file rendering.
- **Model Announcement**: Emits model name in the streaming accordion header once per agent per request for runtime transparency.
- **Background Runner & `/execute_task` Endpoint**: Houses a secondary async runner (`background_app`) utilizing the `background_agent` that listens on `/execute_task` to process background operational pipeline workflows and scheduled cron task jobs.

#### Data Viewer Dashboard

A lightweight Flask application deployed as a **Cloud Run Function (Gen2)** that provides:

- Real-time polling of the Firestore collection
- Bento Grid card layout for each operational document
- KPI summary cards (Total Records, Requires Action, Resolved)
- Chart.js-powered status distribution chart
- Interactive audit trail / activity log
- Add, Update Status, and Delete operations

#### A2UI (Agent-to-UI) Protocol

The A2UI integration provides rich interactive UI components in Gemini Enterprise:

- **Protocol Version**: **A2UI v0.9** (`VERSION_0_9`). Every server-to-client message is stamped `"version": "v0.9"` and carries exactly one of `createSurface` / `updateComponents` / `updateDataModel` / `deleteSurface`. `DataPart`s use the `application/json+a2ui` MIME type — despite the SDK naming it `DEPRECATED_A2UI_MIME_TYPE`, it is the only one Gemini Enterprise renders.
- **Schema Management**: `A2uiSchemaManager(version=VERSION_0_9, catalogs=[CatalogConfig.from_path(...)], schema_modifiers=[remove_strict_validation])` loads the **Gemini Enterprise composite catalog** (52 components: 28 `Material*`, the 18 basic v0.9 primitives, and the Gemini Enterprise-only `Canvas`, `VegaChart`, `GcbpTable`, `InteractiveChart`; `IFrameSrcdoc` and `IFrameUrl` are present in the upstream catalog file but disabled in the agent prompt and healed at runtime because inline A2UI iframe rendering is disabled by default in Gemini Enterprise). The catalog JSON is fetched into `adk_agent/app/catalogs/` at setup time; its `catalogId` is the gstatic URL it was fetched from.
- **Tag-Based Extraction**: The agent wraps UI payloads in `<a2ui-json>` tags. The stream parser extracts, heals, and validates these payloads.
- **DataPart Conversion**: A2UI JSON payloads are converted to A2A `DataPart` objects for proper rendering in Gemini Enterprise.
- **Interactive Components**: `MaterialCard`, `MaterialColumn`/`MaterialRow`, `MaterialButton` (flat `label`), `MaterialDivider`, `MaterialTabs`, `MaterialText`, `MaterialIcon`, `MaterialImage`, `MaterialDialog`, `MaterialTable`, `MaterialChips`/`MaterialSelect`/`MaterialInput`, `VegaChart`, `Canvas`, and suggestion chip bars. A component is flat — `{"id", "component": "MaterialText", "text": "..."}` — with plain JSON values and a plain array of child ids; the client renders the component whose id is `root`.
- **Form Data Binding**: Interactive forms use `updateDataModel` messages (`{surfaceId, path, value}` with plain JSON values) for initial state, and `{"path": "/form/..."}` bindings on `MaterialInput`, `MaterialSelect`, `MaterialChips`, `MaterialSlider`, `MaterialCheckbox`, and `MaterialDatepicker`.
- **Actions & Presses**: An interactive component dispatches `{"action": {"event": {"name", "context": {"prompt": "..."}}}}`. Gemini Enterprise posts the literal `context.prompt` as the user's chat message (omit it and the user sees "User action triggered"), and the intent is encoded in the event `name` so it survives a lost context value. The press comes back as an A2A **DataPart** `{"version": "v0.9", "action": {...}}`; `part_converters.py` folds it into this runtime's `{"userAction": {...}}` text envelope at the edge, so every downstream press consumer is unchanged.
- **Welcome Onboarding Card**: Rendered on the first user interaction. Features a customized list of key capabilities using `MaterialIcon` + `MaterialText` rows and action buttons designed to initiate immediate/background operations.
- **Workflow Execution Plan**: Standardized layout for batch operations. Features a mandatory subtitle declaring sequential pipeline step order, connector arrows (` ↓ `), numbered step prefixes (`Step N/M :`), real-time status icons (`play_arrow`, `check_circle`, `hourglass_empty`, `pan_tool`, `error`), and dual control rows (Execution Mode buttons and Control buttons). Employs a progress variant for real-time console status sync.
- **Context-Aware Suggestion Chips**: Section added at the end of every response on its own `suggestions` surface (root -> `MaterialRow` of `MaterialButton`s) with context-aware labels to expand conversation paths. Spacing comes from the `style` allowlist (`gap`, `marginTop`, ...), not from spacer components.
- **Fallback**: If the stream parser fails, a regex-based fallback extracts A2UI blocks to prevent data loss.

---

### 14.4 MCP Server Integration

#### Built-in MCP Servers

| Server | Transport | Description |
|---|---|---|
| **BigQuery MCP** | StreamableHTTP | SQL execution (SELECT + full DML), schema exploration |
| **Google Maps MCP** | StreamableHTTP | Places, routes, geocoding |
| **Firestore MCP** | StreamableHTTP | Document CRUD, collection management |
| **Dataplex (Knowledge Catalog) MCP** | StreamableHTTP | Semantic asset discovery, entry lookup, and relationship context mapping |

#### MCP Server Catalog

The frontend includes a curated MCP catalog with servers organized into categories:

| Category | Servers |
|---|---|
| **Government & Legal** | US Government Open Data, US Legal & Legislation |
| **Finance & Markets** | Yahoo Finance |
| **Social & Communication** | LINE Bot, Slack (managed remote) |
| **Productivity** | Notion (managed remote, OAuth via dynamic client registration) |
| **Japan-Specific** | MLIT Data Platform, Japanese Tax Law, Japanese Labor Law, National Diet Proceedings |
| **Environment & Weather** | Weather Data |
| **Google Official** | Google Workspace MCP (Gmail, Drive, Calendar, People) |

The catalog also includes **recipe bundles** — pre-configured combinations of MCP servers for common demo scenarios (e.g., Public Data & Climate Analyst, Regulatory & Legislative Monitor, Japan Business Intelligence, Japan Climate & Logistics).

#### MCP Server Types

| Type | Transport | Provisioning |
|---|---|---|
| **Sidecar (GitHub)** | `supergateway` stdio→StreamableHTTP (`--sessionStateless`) | Cloned into Docker image, bridged via `supergateway` on a per-port basis |
| **Remote Managed (Slack)** | StreamableHTTP direct | OAuth2 flow during setup; token stored in Secret Manager |
| **Remote Managed (generic)** | StreamableHTTP direct | Auth mode probed at import time; credentials stored as one JSON blob per server in Secret Manager and refreshed at run time |
| **Google Workspace** | StreamableHTTP direct | MCP OAuth with token passthrough from Gemini Enterprise |

#### Custom MCP Import (GitHub URL)

Users can import any GitHub-hosted MCP server by providing the repository URL. The system:
1. Fetches repository contents via Gemini-powered analysis (`gemini-3.5-flash-lite`)
2. Identifies the entrypoint, language, required environment variables, and capabilities
3. Generates the Dockerfile sidecar configuration and `supergateway` bridge commands
4. Supports deduplication to prevent adding the same server twice

#### Remote MCP Import (endpoint URL)

Users can also paste the URL of any managed remote MCP server (for example
`https://mcp.notion.com/mcp`). The generator probes the endpoint and derives the
auth mode from the protocol itself, rather than from a hardcoded per-vendor list:

| Detected `auth_type` | How it is detected | What setup does |
|---|---|---|
| `none` | an unauthenticated `initialize` succeeds | nothing — the server is called directly |
| `oauth2_dcr` | RFC 9728 / RFC 8414 metadata advertises a `registration_endpoint` | registers an OAuth client (RFC 7591) and runs the PKCE authorization (RFC 7636) during setup |
| `oauth2_manual` | OAuth metadata, but no dynamic registration | prompts for a client ID/secret you created yourself, then runs PKCE |
| `bearer_token` | a credential is required, but no OAuth metadata is published | prompts for a long-lived token |

Each server gets one Secret Manager secret holding a single JSON blob
(`access_token`, `refresh_token`, `client_id`, `client_secret`, `token_endpoint`,
`resource`, `expires_in`, `issued_at`), bound to one `RMCP_<SERVER>_AUTH`
environment variable. At run time the agent refreshes the access token shortly
before it expires and writes rotated refresh tokens back as a new secret version.
Authorization is optional at deploy time: if you skip it, the demo still deploys
and the agent simply starts without that toolset. Tool names are prefixed per
server, so several remote servers can be attached without colliding.

---

### 14.5 Data Flow Architecture

```mermaid
graph TD
    User([User Prompt via Gemini Enterprise]) --> A2AServer[FastAPI A2A Server]
    A2AServer -->|Chat Request| RootAgent[root_agent - Coordinator]
    RootAgent -->|complex inline tasks| DeepAgent[deep_analysis_agent - Analytical Sub]
    RootAgent -->|register_background_task| FirestoreDB[(Firestore DB)]
    
    A2AServer -->|/execute_task| BackgroundAgent[background_agent - Background Worker]
    FirestoreDB -.->|Pulls Task| BackgroundAgent

    subgraph "MCP Toolsets (StreamableHTTP)"
        RootAgent --> BQToolset[BigQuery MCP]
        RootAgent --> MapsToolset[Maps MCP]
        RootAgent --> FSToolset[Firestore MCP]
        RootAgent --> DPToolset[Dataplex MCP]
        RootAgent --> SlackMCP[Slack MCP - optional]
        RootAgent --> CustomMCP[Custom MCP - optional]
        RootAgent --> WorkspaceMCP[Workspace MCP - optional]

        DeepAgent --> BQToolset
        DeepAgent --> MapsToolset
        DeepAgent --> FSToolset
        DeepAgent --> DPToolset
        
        BackgroundAgent --> BQToolset
        BackgroundAgent --> MapsToolset
        BackgroundAgent --> FSToolset
        BackgroundAgent --> DPToolset
        BackgroundAgent --> CustomMCP
    end

    subgraph "External Resources"
        BQToolset --> BigQuery[(BigQuery Dataset)]
        MapsToolset --> GoogleMaps[Google Maps API]
        FSToolset --> FirestoreDB
        DPToolset --> Dataplex[(Dataplex Catalog)]
        SlackMCP --> SlackAPI[Slack API]
        CustomMCP --> ExternalSystem[External System e.g. Redmine]
        WorkspaceMCP --> Workspace[Gmail / Drive / Calendar / People]
    end

    subgraph "Agent-to-UI - A2UI"
        RootAgent -- "A2UI JSON via DataPart" --> GE[Gemini Enterprise UI]
        FirestoreDB -. "Real-time Snapshot" .-> DataViewer[Data Viewer Dashboard]
    end

    RootAgent -- "generate_image" --> GeminiImage[Gemini Flash Image]
    DeepAgent -- "generate_image" --> GeminiImage
    BackgroundAgent -- "generate_image" --> GeminiImage
    GeminiImage --> GCSArtifact[(GCS Artifact Bucket)]
    GCSArtifact --> GE

    RootAgent -- "publish_dashboard" --> GCSDash[(GCS Dashboards Bucket)]
    DeepAgent -- "publish_dashboard" --> GCSDash
    BackgroundAgent -- "publish_dashboard" --> GCSDash
    GCSDash --> GE

    GE -- "User Action / Approval" --> A2AServer
```

---

### 14.6 Deployment Configuration

The setup script deploys the agent directly to Google Cloud Run and supports model overrides and automated cleanup via CLI flags:

```bash
# Default models (gemini-4-hydrogen)
bash setup-demo-xxx.sh

# Override models
bash setup-demo-xxx.sh --model-analysis-agent gemini-4-neon --model-root-agent gemini-3.5-flash-lite

# Cleanup
bash setup-demo-xxx.sh --cleanup
```

The script automates the full deployment flow:
1. **Cloud Run Deployment**: The FastAPI Agent is containerized and deployed to Cloud Run with `--min-instances 0` to avoid continuous running costs while ensuring availability.
2. **Gemini Enterprise Registration**: The script scans for existing Gemini Enterprise apps in your Google Cloud project (regions: `global`, `us`, `eu`) and automatically registers the Cloud Run agent service URL.

### Deployment Architecture

```mermaid
graph LR
    subgraph "Google Cloud Project"
        GE[Gemini Enterprise] -- "A2A Protocol" --> CR[Cloud Run Service<br/>FastAPI + ADK Agent]
        CR -- "StreamableHTTP" --> BQ_MCP[BigQuery MCP Server]
        CR -- "StreamableHTTP" --> Maps_MCP[Maps MCP Server]
        CR -- "StreamableHTTP" --> FS_MCP[Firestore MCP Server]
        CR -- "StreamableHTTP" --> DP_MCP[Dataplex MCP Server]
        CR -- "StreamableHTTP" --> Slack_MCP[Slack MCP Server<br/>optional managed]
        CR -- "GCS Upload & Sign" --> GCSArtifact[(GCS Artifact Bucket<br/>images)]
        CR -- "GCS Upload & Sign" --> GCSDash[(GCS Dashboards Bucket<br/>interactive HTML)]
        GCSArtifact -. "Render URL" .-> GE
        GCSDash -. "Open Link" .-> GE
        Viewer[Data Viewer<br/>Cloud Run Functions Gen2]
        Viewer -. "Firestore Client" .-> FS[(Firestore)]
    end
```

---

### 14.7 Synthesized Project Structure

After running the setup script, the following directory structure is created:

```
~/demo-<domain>-<suffix>/
├── setup-demo-<domain>-<suffix>.sh   # The setup script itself
├── .venv/                             # (Optional) Python virtual environment (for local autocomplete)
├── .env                               # Runtime environment variables
│                                      # (AGENT_MODEL, AGENT_MODEL_LITE, etc.)
├── .python-version                    # Python 3.11
├── pyproject.toml                     # ADK project metadata
├── requirements.txt                   # Python dependencies
├── Dockerfile                         # Container build definition
│                                      # (includes supergateway for custom MCP)
├── .dockerignore                      # Excludes .venv from Docker
├── adk_agent/
│   └── app/
│       ├── __init__.py
│       ├── agent.py                   # LlmAgent definitions (root_agent, deep_analysis_agent, background_agent)
│       │                              # + A2UI schema manager + ContextCacheConfig + plugins
│       ├── tools.py                   # MCP toolset factories + generate_image
│       │                              # + Workspace MCP + Slack MCP
│       ├── fast_api_app.py            # A2A server, background task runner, streaming, middleware
│       ├── part_converters.py         # A2A↔Gen AI type conversion utilities
│       ├── examples/0.9/              # A2UI v0.9 composite-catalog example JSONs
│       └── catalogs/                  # gemini_enterprise_composite_catalog.json (fetched at setup)
└── viewer_app/
    └── main.py                        # Flask Data Viewer (deployed to Cloud Run Functions)
```

---

### 14.8 Execution Sequence

### Example: User updates a database record via the agent

1. **Prompt**: The user says in Gemini Enterprise: *"Approve safety issue #104 and log update notes."*
2. **A2A Routing**: Gemini Enterprise sends the message via A2A JSON-RPC to the Cloud Run FastAPI server.
3. **Model Announcement**: The server emits a `🧠 Model: gemini-4-hydrogen` status event in the thinking accordion.
4. **Reasoning**: The `root_agent` identifies a write request and plans to use the Firestore MCP toolset.
5. **Confirmation**: The agent renders an A2UI confirmation card (via `<a2ui-json>` tags) showing before/after data with Approve/Reject buttons and an `updateDataModel` for pre-populated fields.
6. **User Approval**: The user clicks "Approve" in the interactive card, which sends an action DataPart (`action.event.name` plus a `context.prompt` string) back to the agent.
7. **Tool Execution**: The agent invokes the Firestore MCP `update_document` tool.
8. **A2UI Cleanup**: The agent issues a `deleteSurface` command to remove the confirmation card, then renders a success summary card with follow-up suggestion chips.
9. **Real-time Sync**: The Data Viewer dashboard independently detects the Firestore change and updates its Bento Grid display.

---

### 14.9 Design Patterns & Stability Patches

### Schema Compatibility
- **`_safe_dereference_schema`**: Patches ADK's internal `_dereference_schema` function to handle complex nested JSON schemas with `$ref` and `$defs` — prevents validation errors when registering MCP tools with deeply nested schemas (e.g., Firestore). Includes JSON Pointer resolution for arbitrary `$ref` paths.
- **`_ensure_types`**: Transforms incorrectly formatted schema properties (e.g., string literals where objects are expected). Flattens `anyOf`/`oneOf` to the first non-null variant for Gemini API compatibility.

### Network & Session Stability
- **HTTP/2 Disable Patch**: Monkeypatches `httpx.AsyncClient` to force HTTP/1.1 connections, preventing intermittent connection resets with MCP servers.
- **MCP CancelScope Fix**: Patches `SessionContext._run()` to remove `asyncio.wait_for()` wrapper, fixing "Attempted to exit cancel scope in a different task" errors in AnyIO.
- **Graceful Error Handling**: `ADK_ENABLE_MCP_GRACEFUL_ERROR_HANDLING=1` environment variable enables ADK's built-in error recovery for MCP tool failures.
- **Extended Timeouts**: MCP connections use 300s read / 60s connect timeouts with async-safe token caching to handle sidecar cold starts.

### A2UI Rendering
- **Bento Layout Strategy**: All UI screens use compact grid layouts to prevent visual clutter in presentations.
- **A2UI Stream Parser**: Uses the SDK's `A2uiStreamParser` for incremental JSON healing, component validation, and streaming.
- **Regex Fallback**: When the stream parser fails on malformed JSON, a regex-based fallback extracts A2UI blocks to prevent data loss.
- **Artifact Text/Media Separation**: `fast_api_app.py` separates text and media parts — text is cleared on each tool call so only the final model turn's text appears in the artifact, while images and A2UI cards are always preserved.

### Deployment Resilience
- **Ingress Org-Policy Graceful Failure**: Setup scripts detect and gracefully handle organization policies that block unauthenticated Cloud Run endpoints (e.g., `constraints/iam.allowedPolicyMemberDomains`).
- **Static Agent Card**: The A2A server builds an `AgentCard` without connecting to MCP servers at startup, preventing hangs from slow/broken MCP connections. MCP tool connections happen lazily on first user request.
- **Parallel BQ Loading**: BigQuery table loading uses `xargs -P 5` for parallel CSV uploads.
- **Scale to Zero**: Cloud Run deployments use `--min-instances 0 --max-instances 1` so an idle demo costs nothing between conversations. Three mechanisms make that safe: background runs are dispatched through a **Cloud Tasks** queue (so they survive the turn that started them, retry if the instance is recycled, and wake a cold service), ADK sessions are mirrored to Firestore and rehydrated on a cold start, and a worker heartbeat plus an abandoned-run sweep finalize anything that dies with its instance. The cost is a cold start on the first message after an idle gap (measured: ~+25s on that one message). Export `MIN_INSTANCES=1` before running the setup script to keep a warm instance for a live presentation.
- **Supergateway Stateless Sessions**: Custom MCP sidecars use `supergateway --sessionStateless` to prevent process accumulation from multiple client connections.

### Token Management
- **Token Extraction Middleware**: A Starlette middleware captures OAuth tokens from multiple sources (Authorization header, x-authorization header, JSON body) and stores them in `builtins._workspace_oauth_token` for Workspace MCP authentication passthrough.
- **Async Token Cache**: MCP authentication tokens are cached with async-safe locking and automatic expiry refresh.

### Agent Resilience
- **Context Caching**: `ContextCacheConfig` caches the system instruction and A2UI schema (>= 4096 tokens) for 1 hour with 10-invocation revalidation, reducing time-to-first-token.
- **Events Compaction**: `EventsCompactionConfig` compacts event history every 20 events with a 3-event overlap to prevent context window overflow in long conversations.
- **ReflectAndRetryToolPlugin**: Automatically retries failed tool calls with error reflection, improving robustness against transient MCP failures.
- **Tool Name Deduplication**: `get_custom_mcp_toolsets` uses `tool_name_prefix` to prevent "Duplicate function declaration" errors when multiple MCP servers expose identical tool names.
- **Retry Options**: Both models are configured with `HttpRetryOptions` (8 attempts, exponential backoff 2s–60s) specifically targeting HTTP 429 (Resource Exhausted) errors.

---

## 15. Agent Skill (Deploy from a Coding Agent)

`skills/ge-demo-generator/` is the same generator packaged as an **Agent Skill** — a
`SKILL.md` plus its reference material and file templates — for people who would rather
drive the whole thing from a coding agent than from the web app.

The two front ends build the same demo and differ in who does the work:

| | Web app (sections 1-14) | Agent Skill (this section) |
|---|---|---|
| You need | An Apps Script deployment | A coding agent that reads `SKILL.md`, plus `gcloud`, `python3` and [`uv`](https://docs.astral.sh/uv/) |
| Research | The wizard asks, Gemini researches the domain | The agent researches the domain and confirms the requirements in conversation |
| Sample data | Synthesized by the generator | Synthesized by the agent, per the data model you approve |
| Deployment | You run the generated setup script in Cloud Shell | The agent runs it and reads the output back |
| Failures | You read the log | The agent verifies eight layers after the deploy and repairs what it can |

### Installing it

Copy the skill directory to wherever your agent looks for skills, or point the agent at it
in a checkout of this repository:

```bash
git clone --filter=blob:none --sparse https://github.com/GoogleCloudPlatform/generative-ai.git
cd generative-ai
git sparse-checkout set search/gemini-enterprise/ge-demo-generator/skills
```

Then ask for a demo in your own words — "build me a Gemini Enterprise demo for example.com"
— or invoke it by name if your agent supports slash commands (`/ge-demo-generator`).

### What it does

1. **Researches the customer** from a domain or a business goal, in the language that domain
   implies, and offers the automatable workflows it finds.
2. **Confirms the requirements, then shows a Demo Architecture & Data Model Plan** — a Mermaid
   ER diagram, the Drive file lineage, the target project — and waits for your approval.
   Nothing is created before that gate.
3. **Generates the sample data and the external documents** (PDF, Excel, scanned images) and
   uploads them to the Google Drive of the account running the deploy, over the Drive v3 REST
   API with the token `gcloud` already holds. Sign in with `gcloud auth login
   --enable-gdrive-access` first — a plain login carries no Drive scope, and without it the
   documents still reach Cloud Storage but there is no Drive copy.
4. **Scaffolds the ADK multi-agent project** from `templates/`, filling in only the
   business-context placeholders.
5. **Provisions in dependency order** — BigQuery and Firestore, the Agent Engine Sandbox, the
   Data Viewer, the agent on Cloud Run, the background task subscription.
6. **Registers the agent with Gemini Enterprise**, with Workspace authorization when asked for.
7. **Verifies the deployment across eight layers and repairs what it can** before reporting.
8. **Hands back the links and seven demo prompts**, localized, and a one-command teardown.

### Its templates are its own

`skills/ge-demo-generator/templates/` is a separate copy of the runtime files from
`agent_template/`, and the two are allowed to differ: `agent_template/` is what the web app's
setup script fetches at run time, while the skill's copy is what the skill scaffolds and
carries features the web app does not have (it generates external sample documents and can
index them with a DataStore connector, for one). Change one and you have not changed the other.

---

