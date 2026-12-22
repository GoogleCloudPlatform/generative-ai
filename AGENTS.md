# Repository agent instructions

This repository hosts focused, self-contained tutorials and short code samples
for generative AI on Google Cloud. Keep every contribution as simple and
straightforward as possible.

## Skills

Use these skills when writing or editing content. If a skill is already
installed locally in your agent environment, use that version. Otherwise, ask
before installing if it requires network access or changes to global agent
config, and follow the upstream README. If you cannot install it, read its
`SKILL.md` if accessible or follow the principles below:

- **Google Cloud skills**
  ([google/skills](https://github.com/google/skills/tree/main/skills/cloud)):
  use the official Google Cloud Agent Skills when writing code for Google
  Cloud products and APIs (for example, Gemini platform, Cloud Run, BigQuery,
  and IAM). Install with `npx skills add google/skills` if approved.
- **humanizer** ([blader/humanizer](https://github.com/blader/humanizer)): keep
  prose plain, direct, and free of AI filler.
- **ponytail**
  ([dietrichgebert/ponytail](https://github.com/dietrichgebert/ponytail)): keep
  code minimal and solve the task with the smallest clear change.

## Before creating new content

1. **Check for duplicates first.** Search `README.md`, folders, and filenames
   for overlapping topics. If a similar notebook or sample already exists, point
   it out and suggest updating or extending it instead of adding a new file.
2. **Ask the user before writing** in one short round of questions (unless they
   already gave the answers):
   - Who is the target audience, and what background can we assume?
   - Why is this sample needed, and what problem does it solve?
   - What is the single core outcome a reader should get from it?
3. **Check scope.** This repo is for tutorials (`.ipynb` notebooks and short
   scripts) that teach one concept or workflow. Do not add new large,
   multi-file, or full-stack applications (web UIs, multi-service backends,
   Docker or Terraform stacks, mobile apps). Route those to dedicated repos:
   - Ready-to-use agents:
     [google/adk-samples](https://github.com/google/adk-samples)
   - Production agent templates:
     [agent-starter-pack](https://github.com/GoogleCloudPlatform/agent-starter-pack)
   - End-to-end solutions and infrastructure:
     [applied-ai-engineering-samples](https://github.com/GoogleCloudPlatform/applied-ai-engineering-samples),
     [genai-factory](https://github.com/GoogleCloudPlatform/genai-factory)
   - Gemma-only samples:
     [google-gemma/cookbook](https://github.com/google-gemma/cookbook)
   - Gemini Developer API samples:
     [google-gemini/cookbook](https://github.com/google-gemini/cookbook)
   - More options: see the **Related Repositories** section of
     [README.md](README.md#related-repositories).

If a user asks for a full application here, offer to scope it down to a minimal
tutorial notebook or open it in the right repository above.

## Writing simple, idiomatic content

- **Reuse existing libraries.** Prefer the Python standard library and
  established packages (such as `pandas`, `pydantic`, `requests`, or `Pillow`)
  over custom helpers for common tasks like CSV or table handling, HTTP calls,
  parsing, and plotting. Avoid adding a heavy dependency for a few lines of
  code.
- **Keep tutorials short and linear.** Avoid unnecessary abstractions, wrapper
  classes, config layers, or "just in case" options. Every cell should teach or
  demonstrate one clear step.
- **Write plain prose and current names.** Check spelling and grammar as you
  write, since CI does not run a spell checker. Use straight ASCII quotes and
  follow [`.agents/PRODUCT_NAMES.md`](.agents/PRODUCT_NAMES.md) for current
  product names.

## Notebooks and scripts

- **Start from the template.** Copy
  [`notebook_template.ipynb`](notebook_template.ipynb) as the base for every new
  notebook. Remove the `[TODO]` markers and delete the `Generate Links` helper
  cell—`./scripts/format.sh` updates the badge and share links automatically.
- **Edit notebooks safely.** Use a notebook-aware tool or `nbformat` script
  rather than fragile raw JSON diffs.
- **Editorial-only edits.** When fixing prose in an existing notebook, preserve
  code cells, outputs, execution counts, and metadata.
- **Use current SDKs and models.** Use the `google-genai` SDK
  (`from google import genai`) and `%pip install`—never `google-generativeai` or
  `!pip`. Follow the client setup and default model ID in
  `notebook_template.ipynb` (or the latest notebook in
  `gemini/getting-started/`).
- **Keep files small.** Clear saved notebook outputs before committing (or keep
  total notebook size under ~500 KB). Never commit base64-embedded images,
  large media, or data files. Reuse existing assets in `gs://github-repo/` (or
  small inline sample data) when possible; otherwise, upload them to Google
  Cloud Storage at a path mirroring the repo (for example,
  `gs://github-repo/generative-ai/<repo-path>/<file>`). If you do not have
  write access, do not commit the file—attach it to the PR (or share a link a
  reviewer can download) and list the intended destination path and its source
  or license in the PR description for a maintainer to upload after review.
- **Do not break existing links.** Existing `blob/main` paths are linked from
  external docs and one-click launchers. Do not move or rename published
  notebooks unless required; if you must, leave a valid one-cell stub `.ipynb`
  pointing to the new path (never use git symlinks, because Colab and Workbench
  parse raw `.ipynb` JSON).
- **Placement, naming, and ownership.** Put new notebooks in existing topic
  folders rather than creating new single-notebook directories. Use lowercase,
  descriptive filenames. Add the author's GitHub profile to the notebook's
  author table and add a `/`-prefixed entry to
  [`.github/CODEOWNERS`](.github/CODEOWNERS).
- **License headers.** Include the Apache 2.0 header on new `.py` and `.sh`
  files (already included in `notebook_template.ipynb`).

## Safety and policy

- This is a public repository. Never hardcode API keys, credentials, or real
  project IDs (use placeholders like `[your-project-id]`), and never include
  internal Google links, domains, API endpoints, project IDs, file paths, or
  internal-only tool names.
- Follow
  [Google's Generative AI Prohibited Use Policy](https://policies.google.com/terms/generative-ai/use-policy).
- Third-party integrations must provide clear technical learning value rather
  than pitching paid or proprietary services.

## Git and scope

- Stay inside the requested scope. Do not opportunistically edit unrelated files
  (revert unrelated changes made by tools and flag issues elsewhere instead).
- Never run `git commit`, `git push`, `git rebase`, or `gh pr create` unless the
  user explicitly asks for that action.

## Before opening a PR

Run the formatting script from the repository root (requires `uv`; runs
`notebook_processor.py`, `ruff`, `nbfmt`, and `zizmor` on changed files):

```bash
./scripts/format.sh
```

CI checks formatting and linting (including `markdownlint` and `prettier` for
Markdown), but does **not** execute notebooks. Run edited notebooks—or ask the
user to confirm they run—before claiming they work or merging.
