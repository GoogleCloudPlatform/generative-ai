"""Stream simulated microphone audio to Gemini Transcribe Live 1 infinitely.

Simulates live microphone input by reading raw PCM audio from a file and
streaming chunks in real time to the Gemini Live API
(`gemini-transcribe-live-1`). Supports infinite streaming by starting a new
Live session whenever `STREAMING_LIMIT` is reached and replaying unfinalized
audio chunks across the stream boundary.

Prerequisites:
    pip install --upgrade google-genai

Authentication (Application Default Credentials):
    gcloud auth application-default login

Usage:
    export GOOGLE_CLOUD_PROJECT="your-project-id"   # or edit PROJECT_ID below
    export AUDIO_PATH="your-audio-file.wav" # must be a wav file or a raw
    LINEAR16 without a header
    python gemini_transcribe_live_1_infinite.py
"""

import asyncio
import os
import shutil
import signal
import time
import wave
from typing import Any

import certifi
from google import genai
from google.genai import types

# Point it at certifi's bundle if not already set.
os.environ.setdefault("SSL_CERT_FILE", certifi.where())

# --- Project / client setup -------------------------------------------------
PROJECT_ID = os.environ.get("GOOGLE_CLOUD_PROJECT", "[your-project-id]")
LOCATION = os.environ.get("GOOGLE_CLOUD_REGION", "us")
DEFAULT_AUDIO_PATH = "sample_audio.wav"
AUDIO_PATH = os.environ.get("AUDIO_PATH", DEFAULT_AUDIO_PATH)

client = genai.Client(enterprise=True, project=PROJECT_ID, location=LOCATION)

MODEL_ID_LIVE = "gemini-transcribe-live-1"
STREAMING_LIMIT = 20_000  # 20 seconds in milliseconds (set to 540_000 for 9 min)
SEND_SAMPLE_RATE = 16_000
CHANNELS = 1
BYTES_PER_SAMPLE = 2
BLOCK_DURATION = 0.1


def get_current_time() -> int:
    """Returns current time in milliseconds."""
    return int(round(time.time() * 1000))


def _parse_offset_ms(offset: str | None) -> int | None:
    """Parses a protobuf Duration string (e.g. `'2.5s'`) into milliseconds."""
    if not offset:
        return None
    return int(round(float(offset.rstrip("s")) * 1000))


def load_pcm_audio(path: str) -> tuple[bytes, int]:
    """Reads raw PCM bytes and sample rate from a WAV or headerless PCM file."""
    try:
        with wave.open(path, "rb") as wav_file:
            return (
                wav_file.readframes(wav_file.getnframes()),
                wav_file.getframerate(),
            )
    except wave.Error:
        with open(path, "rb") as raw_file:
            return raw_file.read(), SEND_SAMPLE_RATE


class ResumableMicrophoneStream:
    """Manages simulated microphone audio and bridging state across restarts."""

    def __init__(
        self,
        audio_path: str = AUDIO_PATH,
        streaming_limit: int = STREAMING_LIMIT,
    ):
        self.pcm_bytes, self.rate = load_pcm_audio(audio_path)
        self.chunk_size = int(self.rate * CHANNELS * BYTES_PER_SAMPLE * BLOCK_DURATION)
        self.streaming_limit = streaming_limit
        self.audio_queue: asyncio.Queue[bytes | None] = asyncio.Queue()
        self.closed = False
        self.start_time = get_current_time()
        self.restart_counter = 0
        self.audio_input: list[bytes] = []
        self.last_audio_input: list[bytes] = []
        self.result_end_time = 0
        self.is_final_end_time = 0
        self.final_request_end_time = 0
        self.bridging_offset = 0
        self.last_transcript_was_final = False
        self.new_stream = True
        self._producer_task: asyncio.Task[None] | None = None

    def __enter__(self) -> "ResumableMicrophoneStream":
        self._producer_task = asyncio.create_task(self._produce_chunks())
        return self

    async def _produce_chunks(self) -> None:
        """Pushes PCM chunks into `audio_queue` at `BLOCK_DURATION` intervals."""
        for offset in range(0, len(self.pcm_bytes), self.chunk_size):
            if self.closed:
                break
            if offset > 0:
                await asyncio.sleep(BLOCK_DURATION)
            if self.closed:
                break
            self.audio_queue.put_nowait(
                self.pcm_bytes[offset : offset + self.chunk_size]
            )
        self.audio_queue.put_nowait(None)

    def close(self) -> None:
        """Signals the microphone stream to stop."""
        self.closed = True
        if self._producer_task is not None:
            self._producer_task.cancel()
        self.audio_queue.put_nowait(None)

    def __exit__(self, exc_type: Any, value: Any, traceback: Any) -> None:
        self.close()

    def consume_bridged_audio(self) -> list[bytes]:
        """Returns unfinalized audio chunks from the previous stream for replay."""
        if not self.new_stream or not self.last_audio_input:
            return []
        self.new_stream = False
        chunk_time = self.streaming_limit / len(self.last_audio_input)
        if chunk_time == 0:
            return []
        self.bridging_offset = max(
            0, min(self.bridging_offset, self.final_request_end_time)
        )
        chunks_from_ms = round(
            (self.final_request_end_time - self.bridging_offset) / chunk_time
        )
        self.bridging_offset = round(
            (len(self.last_audio_input) - chunks_from_ms) * chunk_time
        )
        return self.last_audio_input[chunks_from_ms:]


async def send_microphone_audio(
    session: Any,
    stream: ResumableMicrophoneStream,
    session_stop_event: asyncio.Event,
) -> None:
    """Streams bridged and live PCM audio chunks from `stream` to `session`."""
    mime_type = f"audio/pcm;rate={stream.rate}"
    batch_max_chunks = 10
    try:
        for i, chunk in enumerate(stream.consume_bridged_audio()):
            if session_stop_event.is_set():
                break
            stream.audio_input.append(chunk)
            await session.send_realtime_input(
                audio=types.Blob(data=chunk, mime_type=mime_type)
            )
            if (i + 1) % batch_max_chunks == 0:
                await asyncio.sleep(0.05)

        while True:
            if get_current_time() - stream.start_time > stream.streaming_limit:
                session_stop_event.set()
                break
            audio_chunk = await stream.audio_queue.get()
            if audio_chunk is None:
                stream.closed = True
                session_stop_event.set()
                break
            stream.audio_input.append(audio_chunk)
            await session.send_realtime_input(
                audio=types.Blob(data=audio_chunk, mime_type=mime_type)
            )
    except Exception as e:  # pylint: disable=broad-exception-caught
        print(f"\nError streaming audio: {e}")
    finally:
        await session.send_realtime_input(audio_stream_end=True)


def _resolve_result_end_time_ms(
    transcription: types.Transcription,
    stream: ResumableMicrophoneStream,
) -> int:
    """Determines the result end offset in milliseconds within the current stream."""
    offset_ms = _parse_offset_ms(getattr(transcription, "end_offset", None))
    if offset_ms is not None:
        return offset_ms
    return stream.bridging_offset + max(0, get_current_time() - stream.start_time)


async def receive_streaming_messages(
    session: Any,
    transcript_buffer: list[str],
    stream: ResumableMicrophoneStream,
    session_stop_event: asyncio.Event,
) -> None:
    """Receives live transcription messages from `session` and prints updates."""
    clear_line = "\r\x1b[2K"
    last_interim = ""
    try:
        while not session_stop_event.is_set():
            turn_completed = False
            async for message in session.receive():
                if (
                    message.voice_activity
                    and message.voice_activity.voice_activity_type
                    == types.VoiceActivityType.ACTIVITY_END
                ):
                    activity_offset_ms = _parse_offset_ms(
                        message.voice_activity.audio_offset
                    )
                    if activity_offset_ms is not None:
                        stream.result_end_time = max(
                            stream.result_end_time, activity_offset_ms
                        )
                        if stream.last_transcript_was_final:
                            stream.is_final_end_time = activity_offset_ms

                if not message.server_content:
                    continue
                server_content = message.server_content
                msg_turn_done = bool(
                    server_content.turn_complete or server_content.generation_complete
                )
                if msg_turn_done:
                    turn_completed = True

                interim = server_content.interim_input_transcription
                if interim and interim.text:
                    last_interim = interim.text
                    stream.result_end_time = _resolve_result_end_time_ms(
                        interim, stream
                    )
                    stream.last_transcript_was_final = False
                    width = shutil.get_terminal_size((80, 20)).columns
                    line = interim.text
                    if len(line) >= width:
                        line = "…" + line[-(width - 2) :]
                    print(f"{clear_line}{line}", end="", flush=True)

                # Final result: commit it permanently on its own line.
                final = server_content.input_transcription
                if final and final.text:
                    last_interim = ""
                    stream.result_end_time = _resolve_result_end_time_ms(final, stream)
                    stream.is_final_end_time = stream.result_end_time
                    stream.last_transcript_was_final = True
                    transcript_buffer.append(final.text)
                    lang_prefix = (
                        f"[{final.language_code}] " if final.language_code else ""
                    )
                    print(f"{clear_line}{lang_prefix}{final.text}", flush=True)

                if (stream.closed or session_stop_event.is_set()) and msg_turn_done:
                    break

            if not turn_completed:
                break
    except Exception as e:  # pylint: disable=broad-exception-caught
        print(f"\nError transcribing audio: {e}")
    finally:
        if last_interim:
            transcript_buffer.append(last_interim)
            stream.is_final_end_time = stream.result_end_time
            stream.last_transcript_was_final = True


async def streaming_main(
    config: types.LiveConnectConfig,
    audio_path: str = AUDIO_PATH,
    streaming_limit: int = STREAMING_LIMIT,
) -> str:
    """Simulates live microphone audio and streams it infinitely to Gemini Live."""
    transcript_buffer: list[str] = []
    loop = asyncio.get_running_loop()

    with ResumableMicrophoneStream(audio_path, streaming_limit) as stream:
        try:
            loop.add_signal_handler(signal.SIGINT, stream.close)  # Ctrl+C -> stop
        except NotImplementedError:
            pass

        while not stream.closed:
            print(f"\n{stream.streaming_limit * stream.restart_counter}: NEW REQUEST")
            print("Connecting... waiting for setup_complete.")
            async with client.aio.live.connect(
                model=MODEL_ID_LIVE, config=config
            ) as session:
                print("Setup complete — streaming audio (press Ctrl+C to stop).")
                session_stop_event = asyncio.Event()
                stream.start_time = get_current_time()
                stream.audio_input = []

                recv_task = asyncio.create_task(
                    receive_streaming_messages(
                        session, transcript_buffer, stream, session_stop_event
                    )
                )
                send_task = asyncio.create_task(
                    send_microphone_audio(session, stream, session_stop_event)
                )

                await send_task
                try:
                    await asyncio.wait_for(recv_task, timeout=5.0)
                except asyncio.TimeoutError:
                    recv_task.cancel()
                    await asyncio.gather(recv_task, return_exceptions=True)

            stream.final_request_end_time = (
                stream.is_final_end_time if stream.result_end_time > 0 else 0
            )
            stream.result_end_time = 0
            stream.is_final_end_time = 0
            stream.last_audio_input = stream.audio_input
            stream.audio_input = []
            stream.restart_counter += 1
            if not stream.last_transcript_was_final:
                print()
            stream.new_stream = True

    print("\n\nFinal transcript:\n" + " ".join(transcript_buffer))
    return " ".join(transcript_buffer)


if __name__ == "__main__":
    _live_config = types.LiveConnectConfig(
        response_modalities=[types.Modality.TEXT],
        input_audio_transcription=types.AudioTranscriptionConfig(),
    )
    asyncio.run(streaming_main(_live_config))
