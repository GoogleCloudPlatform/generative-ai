# Audio

This directory contains notebooks and resources for working with audio data on Google Cloud, including music generation and speech synthesis.

## Music

The `music` directory contains resources for music generation.

**Notebooks:**

- [Lyria 3 Music Generation](music/getting-started/lyria3_music_generation.ipynb): Learn how to use the API to interact with Lyria 3 to generate music from text prompts.
- [Lyria 2 Music Generation](music/getting-started/lyria2_music_generation.ipynb): Generate music from text prompts with Lyria 2.

## Speech

The [speech](speech/README.md) directory contains resources for speech recognition, translation, and synthesis.

**Getting Started:**

- [Gemini 3.8 Flash Text-to-Speech Generation](speech/getting-started/gemini_3_8_flash_tts.ipynb): Generate studio-grade speech using prebuilt, extended, prompted, and replicated voices with Gemini 3.8 Flash TTS.
- [Gemini 3.1 Flash Text-to-Speech Generation](speech/getting-started/gemini_3_1_flash_tts.ipynb): Generate low-latency, expressive speech and multi-speaker dialogues with Gemini 3.1 Flash TTS.
- [Gemini Transcribe 1](speech/getting-started/gemini_transcribe_1.ipynb): High-accuracy transcription for live streaming and long-form audio (see also [gemini_transcribe_live_1_infinite.py](speech/getting-started/gemini_transcribe_live_1_infinite.py)).
- [Gemini 3.5 Transcribe](speech/getting-started/gemini_3_5_transcribe.ipynb): Transcribe audio synchronously or over the Live API with timestamps, diarization, and custom vocabulary (see also [gemini_3_5_transcribe_live.py](speech/getting-started/gemini_3_5_transcribe_live.py)).
- [Gemini 3.5 Live Translate](speech/getting-started/gemini_3_5_live_translate.ipynb): Perform real-time speech-to-speech and text translation across 70+ languages.

**Use Cases:**

- [Create a Multi-Speaker Podcast with Gemini & Text-to-Speech](speech/use-cases/podcast/multi-speaker-podcast.ipynb): Convert a PDF into a two-speaker podcast audio file.
- [Narrate a Multi-character Story with Gemini and Text-to-Speech](speech/use-cases/storytelling/storytelling.ipynb): Generate and narrate a multi-character play with distinct voices.
