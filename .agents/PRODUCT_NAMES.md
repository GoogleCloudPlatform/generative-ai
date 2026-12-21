# Product names and terminology

Use these current names in prose, headings, and notebook Markdown. For the full
official mapping, see
[Name changes from previous versions](https://docs.cloud.google.com/gemini/platform/name-changes).

## General rules

- **Default to Gemini** when the context is already clear. Use **Gemini
  platform** (lowercase `p`) when referring specifically to the platform.
- **Reserve Gemini Enterprise** for commercial SKUs and editions. Use **Gemini
  for your business** (or **Gemini for business**) only when distinguishing
  business context.
- **Write feature names in lowercase** in prose (capitalize only at the start of
  a sentence or in headings), such as `model garden`, `studio`, `agent runtime`,
  and `agent retrieval`.
- **Add context only on first mention** when a generic term needs disambiguation
  (for example, `inference in Gemini`, then `inference`).
- **Keep code identifiers and URLs intact.** Do not rename package names, API
  service names (`aiplatform.googleapis.com`), IAM roles, or working console
  URLs (`console.cloud.google.com/agent-platform/...`) unless the API or route
  itself changed.

## Platform and features

| Current name                                                  | Previous name / avoid                                                              |
| ------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| Gemini platform (short: Gemini)                               | Gemini Enterprise Agent Platform, Agent Platform, Vertex AI                        |
| Gemini platform API                                           | Gemini Enterprise Agent Platform API, Agent Platform API, Vertex AI API            |
| Gemini platform SDK                                           | Agent Platform SDK, Vertex AI SDK                                                  |
| Google Gen AI SDK (`google-genai`)                            | `google-generativeai` (deprecated)                                                 |
| studio                                                        | Agent Studio, Vertex AI Studio, Generative AI Studio                               |
| model garden                                                  | Agent Platform Model Garden, Vertex AI Model Garden                                |
| agent runtime                                                 | Agent Runtime, Vertex AI Agent Engine, Reasoning Engine                            |
| agent retrieval                                               | Agent Retrieval, Vertex AI Vector Search 2.0                                       |
| vector search in Gemini (then: vector search)                 | Vertex AI Vector Search, Matching Engine                                           |
| agent search on the Gemini platform (then: agent search)      | Agent Search, Vertex AI Search, Vertex AI Agent Builder, Generative AI App Builder |
| Agent Conversation on the Gemini platform                     | Vertex AI Conversation                                                             |
| RAG Engine                                                    | RAG Engine on Agent Platform, Vertex AI RAG Engine                                 |
| Notebooks in Gemini platform (short: Notebooks)               | Agent Platform Notebooks, Vertex AI Notebooks                                      |
| Workbench in Gemini platform (short: Workbench)               | Agent Platform Workbench, Vertex AI Workbench                                      |
| Colab Enterprise                                              | Agent Platform Colab Enterprise, Vertex AI Colab Enterprise                        |
| inference in Gemini (then: inference; batch/online inference) | Vertex AI Inference, Vertex AI Prediction                                          |
| managed training / serverless training                        | Vertex AI Training, Vertex AI Serverless Training                                  |
| managed training clusters                                     | Vertex AI Training Clusters                                                        |
| pipelines in Gemini (then: pipelines)                         | Agent Platform Pipelines, Vertex AI Pipelines                                      |
| feature store                                                 | Agent Platform Feature Store, Vertex AI Feature Store                              |
| model registry                                                | Model Registry on Agent Platform, Vertex AI Model Registry                         |
| model monitoring                                              | Model Monitoring on Agent Platform, Vertex AI Model Monitoring                     |
| model evaluation                                              | Model Evaluation on Agent Platform, Vertex AI Model Evaluation                     |
| experiments in Gemini (then: experiments)                     | Experiments on Agent Platform, Vertex AI Experiments                               |
| Ray on Gemini platform                                        | Ray on Agent Platform, Ray on Vertex AI                                            |
| vision in Gemini (then: vision)                               | Agent Platform Vision, Vertex AI Vision                                            |
| Agent Media Studio                                            | Vertex AI Media Studio                                                             |
| Gemini Live API on the Gemini platform                        | Gemini Live API on Agent Platform, Gemini Live API on Vertex AI                    |
| Agent Development Kit (ADK)                                   | Spell out on first mention, then ADK                                               |
| Model Armor                                                   | Keep as Model Armor                                                                |

## Related products, models, and general terms

| Current name                                                                            | Previous name / avoid                                                          |
| --------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| Gemini                                                                                  | Gemini Enterprise app, Google Agentspace, Duet AI, Bard; avoid "Google Gemini" |
| Gemini for `[industry]` (for example, Gemini for customer experience, Gemini for legal) | Gemini Enterprise for `[Industry]`, Customer Engagement Suite                  |
| `[Model]` on the Gemini platform                                                        | `[Model]` on Agent Platform, `[Model]` on Vertex AI (first-party models)       |
| `[Model]`, available on the Gemini platform (or: in model garden)                       | `[Model]` on Vertex AI (third-party models)                                    |
| Google Cloud                                                                            | Google Cloud Platform, GCP                                                     |
| Google AI Studio                                                                        | MakerSuite                                                                     |
| Gen AI                                                                                  | GenAI                                                                          |
| Cloud Run functions                                                                     | Cloud Functions (2nd gen)                                                      |
