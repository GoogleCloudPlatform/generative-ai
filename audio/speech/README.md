# Speech Recognition and Generation

This directory explores getting-started tutorials and use cases for speech recognition, translation, and generation on Google Cloud using Gemini Audio models on Agent Platform, Cloud Speech-to-Text, and Cloud Text-to-Speech.

## Getting Started

### Text-to-Speech (TTS)

- [Gemini 3.8 Flash Text-to-Speech Generation](getting-started/gemini_3_8_flash_tts.ipynb): Generate expressive speech with Gemini 3.8 Flash TTS and Gemini 3.8 Flash-Lite TTS using prebuilt voices, extended voices, prompted voices, voice replication, and audio tags.
- [Gemini 3.1 Flash Text-to-Speech Generation](getting-started/gemini_3_1_flash_tts.ipynb): Generate low-latency, single- and multi-speaker speech with expressive audio tags using Gemini 3.1 Flash TTS.
- [Get started with Gemini-TTS voices using Text-to-Speech](getting-started/get_started_with_gemini_tts_voices.ipynb): Compare and synthesize speech with Gemini-TTS across both the Cloud Text-to-Speech API and the Agent Platform API, including streaming synthesis and safety filter options.
- [Get started with Chirp 3 HD voices using Text-to-Speech](getting-started/get_started_with_chirp_3_hd_voices.ipynb): Synthesize unary and streaming speech with Chirp 3 HD voices using the Cloud Text-to-Speech API.
- [Get started with Chirp 3: Instant custom voice](getting-started/get_started_with_chirp3_instant_custom_voice.ipynb): Create personalized custom voices from reference audio using Chirp 3 Instant Custom Voice.

### Speech-to-Text (STT) and Live Translation

- [Gemini 3.5 Transcribe](getting-started/gemini_3_5_transcribe.ipynb): Transcribe audio in multiple languages with word-level timestamps, speaker diarization, custom vocabulary, and streaming via the Google Gen AI SDK.
- [Gemini 3.5 Transcribe Live CLI](getting-started/gemini_3_5_transcribe_live.py): Stream live local microphone audio to Gemini 3.5 Transcribe over the Live API.
- [Gemini 3.5 Transcribe Live Infinite CLI](getting-started/gemini_3_5_transcribe_live_infinite.py): Stream simulated microphone audio continuously across rolling Live API sessions with clean boundary handoff.
- [Gemini 3.5 Live Translate](getting-started/gemini_3_5_live_translate.ipynb): Perform low-latency, real-time speech-to-speech and text translation across 70+ languages using the Gemini Live API.
- [Get started with Chirp 3 Transcription](getting-started/get_started_with_chirp_3_transcription.ipynb): Transcribe audio with language-agnostic recognition, batch speaker diarization, and streaming using Chirp 3 and the Cloud Speech-to-Text V2 API.

## Use Cases

- [Create a Multi-Speaker Podcast with Gemini & Text-to-Speech](use-cases/podcast/multi-speaker-podcast.ipynb): Summarize a PDF document into a two-speaker script and synthesize a WAV podcast with Gemini Text-to-Speech.
- [Narrate a Multi-character Story with Gemini and Text-to-Speech](use-cases/storytelling/storytelling.ipynb): Generate a multi-character play script, assign distinct Gemini Text-to-Speech voices per character, and stitch the full audio performance.
