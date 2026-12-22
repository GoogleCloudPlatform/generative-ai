# Entity Extraction with Gemini

## About

This project provides a flexible solution for classifying and extracting structured
information from documents using Gemini family of models via the Gemini Platform API. It
exposes this functionality through a simple Flask-based web server running on Cloud Run.

### When to use this solution

The use of Gemini API for document classification and entity extraction is especially
useful when the structure of the document varies from one document type to another or
when it is unknown. For more structured documents like complex forms, we recommend
taking a look into [Document AI](https://cloud.google.com/document-ai/docs/overview),
that provides powerful mechanisms for entity extraction and layout parsing.


## Overview

The core of this project is a Python script that takes a document and a configuration
ID as input. The configuration specifies which Gemini model to use, the name of the
document type, and a JSON schema of the fields to extract. The script then prompts the
Gemini model to extract the requested information from the document and return it as a
JSON object. It also allows you to classify a document based on a description of the
document type.

This is wrapped in a Flask web application, allowing you to easily integrate document
extraction capabilities into your own services via an HTTP API. We provide a script for
deployment to a service in Cloud Run.

## Features

- **AI-Powered Extraction**: Leverages the multimodal capabilities of Gemini models to
  understand, classify and extract data from documents.
- **Configurable Schemas**: Easily define different extraction schemas for various
  document types (e.g., reports, legal documents) in a central configuration file.
- **JSON Output**: The model is prompted to return structured data in JSON format,
  making it easy to parse and use in downstream applications.
- **Web API**: A simple Flask server exposes the extraction functionality through a
  `/extract` endpoint.
- **Google Cloud Integration**: Built to run on Google Cloud, utilizing Gemini Platform for
  scalable and managed access to Gemini models.

## Architecture

The current solution includes the ability to classify documents and extract entities
based on the specific document type and the fields specified in the configuration using
the Gemini API (online).

![Current Architecture](./images/current_architecture.png)

## Prerequisites

- A Google Cloud Project with the Gemini Platform API enabled.
- Google Cloud SDK installed and authenticated.
- A Google Cloud Storage bucket for hosting the documents to be processed.

## Setup and installation

1.  **Clone the repository:**

    ```bash
    git clone https://github.com/GoogleCloudPlatform/generative-ai.git
    cd generative-ai/gemini/use-cases/entity-extraction
    ```

2.  **Create and activate a Python virtual environment:**

    ```bash
    python3 -m venv venv
    source venv/bin/activate
    ```

3.  **Install dependencies:**

    ```bash
    pip install -r requirements.txt
    ```

4.  **Configure Google Cloud settings:**
    Open `.env` and update the following constant with your Google Cloud project
    details:
    ```bash
    GEMINI_PROJECT_ID="project-id-for-gemini-api"
    ```
    To store evaluation results in Gemini Platform, you can also define an evaluation destination bucket:
    ```bash
    EVAL_DEST="gs://your-bucket-name/evaluations"
    ```
    You can also update the other constants if needed.

## Testing

A simple test case is provided in `document_processing_test.py`.

To run the provided test:

```bash
python document_processing_test.py
```

This will call the relevant functions from `document_processing.py` with sample
documents and assert that the outputs match the expected JSON.

**Note:** Running the test will make live calls to the Gemini Platform API and may incur
costs.

## Usage

### Deploying to Cloud Run

Open `.env` and update the following constants with your Google Cloud project details:

```bash
CLOUD_RUN_PROJECT_ID="project-id-for-cloud-run-deployment"
```

You can also update the other constants if needed.

To deploy the Flask application to Cloud Run, run:

```bash
sh deploy.sh
```

### Sending an Extraction Request

You can send a `POST` request to the `/extract` endpoint with a JSON payload
containing the `extract_config_id` and the `document_uri` (a GCS URI for the PDF).

Here is an example using `curl`. Replace with the URL that you get after you deploy the
service to Cloud Run,

```bash
curl -X POST https://YOUR-CLOUD-RUN-URL/extract \
-H "Content-Type: application/json" \
-H "Authorization: Bearer $(gcloud auth print-identity-token)" \
-d '{
    "extract_config_id": "form_10_q",
    "document_uri": "gs://cloud-samples-data/gen-app-builder/search/alphabet-investor-pdfs/2021Q1_alphabet_earnings_release.pdf"
}'
```

**Expected Response:**

```json
{
  "year": "2021",
  "quarter": "Q1",
  "company_name": "Alphabet Inc.",
  "ceo": "Sundar Pichai",
  "net_income_millions": "17930"
}
```

### Sending a Classification Request

You can send a POST request to the /classify endpoint with a JSON payload containing
the document_uri (a GCS URI for the PDF).
Here is an example using curl. Replace with the URL that you get after you deploy the
service to Cloud Run,

```bash
curl -X POST https://YOUR-CLOUD-RUN-URL/classify
-H "Content-Type: application/json"
-H "Authorization: Bearer $(gcloud auth print-identity-token)"
-d '{
    "document_uri": "gs://cloud-samples-data/gen-app-builder/search/alphabet-investor-pdfs/2021Q1_alphabet_earnings_release.pdf"
}'
```

**Expected Response:**

```json
{
  "class": "form_10_q"
}
```

### Sending a Classification and Extraction Request

You can send a POST request to the `/classify_and_extract` endpoint with a JSON payload
containing the document_uri. The service will first classify the document and then use
the corresponding extraction configuration.

```bash
curl -X POST https://YOUR-CLOUD-RUN-URL/classify_and_extract
-H "Content-Type: application/json"
-H "Authorization: Bearer $(gcloud auth print-identity-token)"
-d '{
    "document_uri": "gs://cloud-samples-data/gen-app-builder/search/alphabet-investor-pdfs/2021Q1_alphabet_earnings_release.pdf"
}'
```

**Expected Response:**

```json
{
  "year": "2021",
  "quarter": "Q1",
  "company_name": "Alphabet Inc.",
  "ceo": "Sundar Pichai",
  "net_income_millions": "17930"
}
```

## Configuration of entities for classification, extraction and prompts

### Entities

The classification and extraction behavior is controlled by the configuration file
`config.json`, which holds the configurations for different document types and the
fields to extract. To add a new document type or field, simply add new key-value pairs.

```json
"your_config_id": {
    "document_name": "A descriptive name for your document type",
    "document_mime_type": "application/pdf",
    "model": "gemini-3.8-flash",
    "fields": {
        "field_key_1": "Description of what to extract for this field",
        "field_key_2": "Another field description"
    }
},
```

Note that you can place the configuration file either locally or in a bucket. You can
define the location of the `CONFIG_PATH` variable in the `.env` file. If the constant
starts with `"gs://"`, the solution will look for the file in GCS, otherwise it will
look for it locally. Example:

```bash
CONFIG_PATH="config.json"
```

For classification, you can define the classes under the classification_config key.
The model will use the descriptions to classify the document.

```json
"classification_config": {
    "document_mime_type": "application/pdf",
    "model": "gemini-3.8-flash",
    "classes": {
        "class_name_1": "Description of the first document class",
        "class_name_2": "Description of the second document class"
    }
}
```

### Prompt

The constants `EXTRACT_PROMPT_TEMPLATE` and `CLASSIFY_PROMPT_TEMPLATE` in
`document_processing.py` are the templates for the prompts sent to the Gemini model.
You can customize it to improve extraction accuracy for your specific use case.

```python
EXTRACT_PROMPT_TEMPLATE = """\
    Based solely on this {document_name}, extract the following fields.
    If the information is missing, write "missing" next to the field.
    Output as JSON.

    Fields:\n
    {fields}
"""
```

## Evaluation

You can assess the quality and accuracy of the document classification model using the Gemini Platform Evaluation Service. The `evaluate.py` script computes the `exact_match` metric comparing the model's prediction against a ground-truth dataset. The evaluation dataset is a subset of images from the RVL-CDIP dataset converted to png.

We also provide a Python notebook `evaluate.ipynb` for interactive experimentation and visualization of the evaluation process.

To run the evaluation script:

```bash
python evaluate.py
```

If you configured `EVAL_DEST` in your `.env` file, the evaluation results and metrics will be persisted to your GCS bucket and viewable in the Google Cloud Console under the Gemini Platform page.

## Further development

We are planning to add the following functionalities to this project:

- Support for Gemini Batch API to enable large-scale asynchronous processing of
  document extraction tasks. This will allow users to submit a batch of documents and
  receive the results when they are ready, which is ideal for high-volume, offline
  workflows.

Future architecture:
![Future Architecture](./images/future_architecture.png)

## Dataset Attribution

This project utilizes the **RVL-CDIP** (Ryerson Vision Lab Complex Document Information Processing) dataset. 

If you use this project or build upon it, please ensure you appropriately credit the dataset creators and the original document sources:

*   **RVL-CDIP Dataset:** Created by Adam W. Harley, Alex Ufkes, and Konstantinos G. Derpanis.
*   **Parent Collection:** The dataset is a subset of the IIT-CDIP Test Collection 1.0.
*   **Original Source:** The documents were originally collected and are maintained by the [UCSF Industry Documents Library](https://www.industrydocuments.ucsf.edu/) (formerly the Legacy Tobacco Document Library).

### Citation

If you are using this code for academic or research purposes, please cite the original RVL-CDIP paper:

```bibtex
 @inproceedings{harley2015icdar,
    title = {Evaluation of Deep Convolutional Nets for Document Image Classification and Retrieval},
    author = {Adam W. Harley and Alex Ufkes and Konstantinos G. Derpanis},
    booktitle = {International Conference on Document Analysis and Recognition (ICDAR)},
    year = {2015},
    pages = {991--995}
}
```

## Authors

- **Author:** [Ariel Jassan](https://github.com/arieljassan)
- **Contributor:** [Ben Mizrahi](https://github.com/benmizrahi)

## Disclaimer

This repository itself is not an officially supported Google product. The code in this
repository is for demonstrative purposes only.
