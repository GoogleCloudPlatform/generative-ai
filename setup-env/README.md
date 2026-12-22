# Setup instructions to use Generative AI on Google Cloud

This folder contains instructions on:

- Setting up your Google Cloud project
- Notebook environments
  - Setting up Colab
  - Setting up Workbench
- Installing the Google Gen AI Python SDK

## Setting up your Google Cloud project

1. [Select or create a Google Cloud project](https://console.cloud.google.com/cloud-resource-manager).

2. [Make sure that billing is enabled for your project](https://cloud.google.com/billing/docs/how-to/modify-project).

3. [Enable the required APIs](https://console.cloud.google.com/flows/enableapi?apiid=aiplatform.googleapis.com,storage.googleapis.com) (AI Platform API and Cloud Storage API) for Gemini platform.

## Notebook environments

### Colab

[Google Colab](https://colab.research.google.com/) allows you to write and execute Python in your browser with minimal setup.

To use Colab with this repo, select the **Open in Colab** link at the top of any notebook file in this repo to open it in Colab. Then follow the instructions within.

For Colab, authenticate so that you can use Google Cloud:

```py
from google.colab import auth

auth.authenticate_user()
```

### Workbench

[Workbench](https://cloud.google.com/vertex-ai-workbench) is the JupyterLab notebook environment on Google Cloud, which lets you create and customize notebook instances without extra authentication steps.

#### Creating your notebook instance

To create a new Workbench instance, follow the [instructions to create a Workbench instance](https://cloud.google.com/vertex-ai/docs/workbench/instances/create).

#### Using this repository on Workbench

After starting the notebook instance, open a Terminal in JupyterLab and clone this repository (using a shallow, blobless clone keeps the download fast):

```sh
git clone --filter=blob:none --depth=1 https://github.com/GoogleCloudPlatform/generative-ai.git
```

#### Local development

- Install the [Google Cloud CLI](https://cloud.google.com/sdk).

- Create Application Default Credentials:

  ```bash
  gcloud auth application-default login
  ```

## Google Gen AI Python SDK

Install the latest Google Gen AI SDK:

```sh
%pip install --upgrade --quiet google-genai
```

Initialize the client with your Google Cloud `PROJECT_ID` and `LOCATION`:

```py
from google import genai

PROJECT_ID = "your-project-id"
LOCATION = "global"

client = genai.Client(enterprise=True, project=PROJECT_ID, location=LOCATION)
```
