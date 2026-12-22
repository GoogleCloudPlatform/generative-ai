# Agents

This directory contains samples and resources for building AI agents with Google Cloud.

## Subdirectories

### adk

The `adk` directory contains information about the Agent Development Kit (ADK).

### agent_engine

The `agent_engine` directory contains notebooks that demonstrate how to use Agent Engine on Agent Platform.

**Notebooks:**

- [Get started with Agent Platform Memory Bank](agent_engine/memory_bank/get_started_with_memory_bank.ipynb): Learn how to use Agent Platform Memory Bank to build stateful, context-aware conversational AI agents.
- [A2A on Agent Engine](agent_engine/tutorial_a2a_on_agent_engine.ipynb): A tutorial on how to run a simple agent on Agent Engine.
- [Claude with ADK on Agent Engine](agent_engine/tutorial_claude_with_adk_on_agent_engine.ipynb): A tutorial on using the Claude model with ADK on Agent Engine.
- [Get Started with Code Execution](agent_engine/tutorial_get_started_with_code_execution.ipynb): A tutorial on how to get started with code execution on Agent Engine.
- [Get Started with Live API on Agent Engine](agent_engine/tutorial_get_started_with_live_api_on_agent_engine.ipynb): A tutorial on how to get started with a live API on Agent Engine.
- [MCP on Agent Engine](agent_engine/tutorial_mcp_on_agent_engine.ipynb): A tutorial on how to use the Model Context Protocol (MCP) on Agent Engine.
- [Detect anomalous agent behavior with Agent Anomaly Detection](agent_engine/tutorial_agent_anomaly_detection.ipynb): Deploy an ADK agent with an over-permissive tool, simulate an attack, and read the anomaly findings.

### gemini_data_analytics

The `gemini_data_analytics` directory contains notebooks that demonstrate how to use Gemini for data analytics.

**Notebooks:**

- [Intro to Gemini Data Analytics (HTTP)](gemini_data_analytics/intro_gemini_data_analytics_http.ipynb): An introduction to using Gemini for data analytics with the HTTP API.
- [Intro to Gemini Data Analytics (SDK)](gemini_data_analytics/intro_gemini_data_analytics_sdk.ipynb): An introduction to using Gemini for data analytics with the Python SDK.

### self-evolving-ai

The `self-evolving-ai` directory contains **Project Chrysalis**, a reference architecture for governed, self-evolving AI agents built with ADK and Gemini on Google Cloud. A multi-agent SRE system diagnoses a live outage, synthesizes and mounts its own Cloud KMS-signed mitigation tool, attributes credit to each action, distills operational principles into memory, and rewires its own agent topology behind a Human-in-the-Loop gate.

- [Self-Evolving AI (Project Chrysalis)](self-evolving-ai/README.md): Architecting governed, self-evolving AI agents on Gemini Enterprise Agent Platform.

### pooled-multi-tenant-agents

The `pooled-multi-tenant-agents` directory contains a companion sample for B2B SaaS multi-tenant AI agents on shared Google Cloud infrastructure using FastAPI, `google-genai`, and Terraform. It enforces `Tenant ∩ User ∩ Agent` isolation across an ingress gateway (issuer-bound OIDC, RFC 9449 DPoP, ES256 `ctx+jwt`), an out-of-process credential broker, CMEK-encrypted sessions, **Memory Bank in Gemini** IAM CEL scopes, and **AlloyDB for PostgreSQL** `FORCE ROW LEVEL SECURITY`.

- [Pooled Multi-Tenant AI Agents on Google Cloud](pooled-multi-tenant-agents/README.md): Reference code, Terraform configs, `demo.py` walkthrough, and cross-tenant isolation tests.

### Additional Subdirectories

- [adk-gemma-agentops/](adk-gemma-agentops/): AgentOps reference architecture on Google Cloud with ADK and Gemma 4.
- [cloud_run/](cloud_run/): Deploying stateful ADK agents with memory on Cloud Run.
- [gke/](gke/): Deploying stateful ADK agents with memory on GKE.
- [managed-agents/](managed-agents/): Getting started notebooks for the Managed Agents API.
- [personalized-agent-swarms/](personalized-agent-swarms/): Personalized multi-agent swarm reference architecture.
- [skill-registry/](skill-registry/): Creating and managing agent skills with Skill Registry.
- [invoice-processing/](invoice-processing/): Invoice processing multi-agent sample.
