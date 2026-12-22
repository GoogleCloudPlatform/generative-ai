# Gemini Enterprise Demo Generator Lite

A standalone Google Apps Script web app that generates Google Workspace demo data
(Docs, Sheets, Slides, optional Office/PDF exports, and AI-generated images) directly
into the **accessing user's own My Drive**, organized under a single `My Demos` folder
with a per-demo Guide Doc. Built for Gemini Enterprise Business Edition (GEBE), which
does not support custom ADK agents — and works seamlessly with Gemini Enterprise
Standard and Plus editions as well.

This is a **separate GAS project** that lives as a subdirectory of the Gemini Enterprise Demo Generator
repo (same pattern as `experimental/mcp-importer/`). It has its own `scriptId` and
deployment; the root project's `clasp push` does not include it.

## How it works

1. **Plan** (`planDemo`) — one Gemini call returns the folder name, demo prompts, and
   the file list with content, in the user's language, anchored to today's date.
   A **Target Persona** selector in the wizard (or a custom role description) anchors
   the whole demo — documents, prompts, and the guide — around that persona's own
   business process, with realistic cross-department hand-offs and research-grounded
   numbers. The goal optimizer (`optimizeGoalWithMagicWand`) and company research
   (`researchCompanyByDomain`) also take the selected persona into account.
2. **Folder** (`createDemoFolder`) — find-or-create `My Demos`, then a per-demo subfolder.
3. **Generate** (`generateOneFile`, called once per file from the frontend) — creates each
   Doc/Sheet/Slide/image in the subfolder; attaches Office/PDF exports when requested.
   Per-file calls keep each execution well under the 6-minute GAS limit.
4. **Finalize** (`finalizeDemo`) — writes the `00_Demo Guide` Doc (overview + prompts +
   delete instructions).

## Setup

Deploy this app into your own Google Cloud project and Google Workspace domain. No external or shared hosted account is required: because the web app runs as `USER_ACCESSING` and writes directly into each user's My Drive, each organization hosts its own instance.

1. In a billed Google Cloud project, enable the required APIs: `aiplatform.googleapis.com`, `drive.googleapis.com`, `sheets.googleapis.com`, `docs.googleapis.com`, and `slides.googleapis.com`. Configure the Google Auth Platform / OAuth consent screen as **Internal** for your Google Workspace organization (required for `"access": "DOMAIN"`).
2. Create a Google Apps Script project, open **Project Settings**, and link it to your Google Cloud **project number**. Set `scriptId` in `.clasp.json` (or run `clasp create` from inside this directory).
3. From inside `ge-demo-generator-lite/`, run `clasp push` (uses the local `.clasp.json`,
   not the repo root one).
4. Set Script Properties via the editor: run `initializeProject(projectId)` — or set
   `PROJECT_ID` manually. Optional: `LOCATION` (default `global`), `MODEL`
   (default `gemini-4-hydrogen`).
5. Deploy as a Web App with **Execute as: User accessing the web app** and **Access: anyone
   in your domain** (matches `appsscript.json`).
6. Each user grants Drive/Docs/Sheets/Slides and Gemini platform consent on first open, and needs
   `roles/aiplatform.user` on `PROJECT_ID`.

## Files

- `appsscript.json` — manifest (scopes, Drive v3 + Sheets v4 advanced services, `USER_ACCESSING`).
- `Code.gs` — backend (planning, generation, export, guide doc).
- `index.html` — single-page frontend (inputs, progress, result).
- `SetupError.html` — shown by `doGet` when Script Properties are missing.
