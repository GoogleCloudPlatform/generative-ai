// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

import { afterEach, describe, expect, it } from 'vitest';
import {
  Fmp4Player,
  type Fmp4PlaybackTelemetry,
  type Fmp4TelemetryEventKind,
} from './fmp4-player';

// ISO BMFF four-character box codes as big-endian uint32 constants.
const BOX_FILE_TYPE = 0x66747970;
const BOX_MOVIE = 0x6d6f6f76;
const BOX_MOVIE_HEADER = 0x6d766864;
const BOX_TRACK = 0x7472616b;
const BOX_TRACK_HEADER = 0x746b6864;
const BOX_MEDIA = 0x6d646961;
const BOX_MEDIA_HEADER = 0x6d646864;
const BOX_HANDLER = 0x68646c72;
const BOX_MEDIA_INFO = 0x6d696e66;
const BOX_VIDEO_MEDIA_HEADER = 0x766d6864;
const BOX_SOUND_MEDIA_HEADER = 0x736d6864;
const BOX_DATA_INFO = 0x64696e66;
const BOX_DATA_REF = 0x64726566;
const BOX_DATA_URL = 0x75726c20;
const BOX_SAMPLE_TABLE = 0x7374626c;
const BOX_SAMPLE_DESC = 0x73747364;
const BOX_AVC_SAMPLE = 0x61766331;
const BOX_AVC_CONFIG = 0x61766343;
const BOX_MP4_AUDIO = 0x6d703461;
const BOX_ELEMENTARY_DESC = 0x65736473;
const BOX_TIME_TO_SAMPLE = 0x73747473;
const BOX_SAMPLE_TO_CHUNK = 0x73747363;
const BOX_SAMPLE_SIZE = 0x7374737a;
const BOX_CHUNK_OFFSET = 0x7374636f;
const BOX_MOVIE_EXTENDS = 0x6d766578;
const BOX_TRACK_EXTENDS = 0x74726578;
const BOX_MOVIE_FRAGMENT = 0x6d6f6f66;
const BOX_FRAGMENT_HEADER = 0x6d666864;
const BOX_TRACK_FRAGMENT = 0x74726166;
const BOX_TRACK_FRAG_HEADER = 0x74666864;
const BOX_DECODE_TIME = 0x74666474;
const BOX_TRACK_RUN = 0x7472756e;
const BOX_MEDIA_DATA = 0x6d646174;

const BRAND_ISOM = 0x69736f6d;
const BRAND_ISO6 = 0x69736f36;
const BRAND_MP41 = 0x6d703431;
const HANDLER_VIDEO = 0x76696465;
const HANDLER_SOUND = 0x736f756e;

// Pre-encoded 64x64 H.264 Constrained Baseline configuration + IDR keyframe and
// 24 kHz mono silent AAC-LC frame (timescale = 24000 ticks/sec: 1 video frame =
// 1000 ticks = 41.67 ms at 24 fps; 1 audio packet = 1024 ticks = 42.67 ms).
const TIMESCALE = 24000;
const VIDEO_FRAME_TICKS = 1000;
const AUDIO_PACKET_TICKS = 1024;

const AVC_CONFIG_RECORD = [
  1, 66, 208, 11, 255, 225, 0, 16, 103, 66, 208, 11, 140, 104, 66, 73, 184, 8,
  104, 8, 60, 34, 17, 168, 1, 0, 4, 104, 206, 60, 128,
];

const H264_IDR_SAMPLE = [
  0, 0, 0, 35, 101, 184, 0, 4, 9, 255, 255, 248, 34, 138, 0, 2, 3, 190, 56, 0,
  8, 20, 71, 0, 1, 0, 153, 57, 57, 58, 235, 174, 186, 235, 174, 186, 235, 174,
  188,
];

const AAC_SILENT_PACKET = [
  0x21, 0x00, 0x49, 0x90, 0x02, 0x19, 0x00, 0x23, 0x80,
];

const AAC_DESC_PAYLOAD = [
  0x03, 25, 0x00, 0x02, 0x00, 0x04, 17, 0x40, 0x15, 0x00, 0x00, 0x00, 0x00,
  0x00, 0xfa, 0x00, 0x00, 0x00, 0xfa, 0x00, 0x05, 2, 0x13, 0x08, 0x06, 1, 0x02,
];

function u16(n: number): number[] {
  return [(n >>> 8) & 0xff, n & 0xff];
}

function u32(n: number): number[] {
  return [(n >>> 24) & 0xff, (n >>> 16) & 0xff, (n >>> 8) & 0xff, n & 0xff];
}

function asciiNull(text: string): number[] {
  return [...Array.from(text).map((c) => c.charCodeAt(0)), 0];
}

function zeros(count: number): number[] {
  return new Array<number>(count).fill(0);
}

function mp4Box(type: number, ...parts: number[][]): number[] {
  const payload = parts.flat();
  return [...u32(8 + payload.length), ...u32(type), ...payload];
}

function mp4FullBox(
  type: number,
  version: number,
  flags: number,
  ...parts: number[][]
): number[] {
  return mp4Box(
    type,
    [version, (flags >>> 16) & 0xff, (flags >>> 8) & 0xff, flags & 0xff],
    ...parts,
  );
}

const IDENTITY_MATRIX = [
  ...u32(0x00010000),
  ...u32(0),
  ...u32(0),
  ...u32(0),
  ...u32(0x00010000),
  ...u32(0),
  ...u32(0),
  ...u32(0),
  ...u32(0x40000000),
];

function buildMuxedInitSegment(): Uint8Array {
  const fileType = mp4Box(
    BOX_FILE_TYPE,
    u32(BRAND_ISOM),
    u32(512),
    u32(BRAND_ISOM),
    u32(BRAND_ISO6),
    u32(BRAND_MP41),
  );

  const movieHeader = mp4FullBox(
    BOX_MOVIE_HEADER,
    0,
    0,
    u32(0),
    u32(0),
    u32(1000),
    u32(0),
    u32(0x00010000),
    u16(0x0100),
    zeros(10),
    IDENTITY_MATRIX,
    zeros(24),
    u32(3),
  );

  const videoTrack = mp4Box(
    BOX_TRACK,
    mp4FullBox(
      BOX_TRACK_HEADER,
      0,
      3,
      u32(0),
      u32(0),
      u32(1),
      u32(0),
      u32(0),
      zeros(8),
      u16(0),
      u16(0),
      u16(0),
      u16(0),
      IDENTITY_MATRIX,
      u32(64 << 16),
      u32(64 << 16),
    ),
    mp4Box(
      BOX_MEDIA,
      mp4FullBox(
        BOX_MEDIA_HEADER,
        0,
        0,
        u32(0),
        u32(0),
        u32(TIMESCALE),
        u32(0),
        u16(0x55c4),
        u16(0),
      ),
      mp4FullBox(
        BOX_HANDLER,
        0,
        0,
        u32(0),
        u32(HANDLER_VIDEO),
        zeros(12),
        asciiNull('VideoHandler'),
      ),
      mp4Box(
        BOX_MEDIA_INFO,
        mp4FullBox(
          BOX_VIDEO_MEDIA_HEADER,
          0,
          1,
          u16(0),
          u16(0),
          u16(0),
          u16(0),
        ),
        mp4Box(
          BOX_DATA_INFO,
          mp4FullBox(
            BOX_DATA_REF,
            0,
            0,
            u32(1),
            mp4FullBox(BOX_DATA_URL, 0, 1),
          ),
        ),
        mp4Box(
          BOX_SAMPLE_TABLE,
          mp4FullBox(
            BOX_SAMPLE_DESC,
            0,
            0,
            u32(1),
            mp4Box(
              BOX_AVC_SAMPLE,
              zeros(6),
              u16(1),
              zeros(16),
              u16(64),
              u16(64),
              u32(0x00480000),
              u32(0x00480000),
              u32(0),
              u16(1),
              zeros(32),
              u16(0x0018),
              u16(0xffff),
              mp4Box(BOX_AVC_CONFIG, AVC_CONFIG_RECORD),
            ),
          ),
          mp4FullBox(BOX_TIME_TO_SAMPLE, 0, 0, u32(0)),
          mp4FullBox(BOX_SAMPLE_TO_CHUNK, 0, 0, u32(0)),
          mp4FullBox(BOX_SAMPLE_SIZE, 0, 0, u32(0), u32(0)),
          mp4FullBox(BOX_CHUNK_OFFSET, 0, 0, u32(0)),
        ),
      ),
    ),
  );

  const audioTrack = mp4Box(
    BOX_TRACK,
    mp4FullBox(
      BOX_TRACK_HEADER,
      0,
      3,
      u32(0),
      u32(0),
      u32(2),
      u32(0),
      u32(0),
      zeros(8),
      u16(0),
      u16(0),
      u16(0x0100),
      u16(0),
      IDENTITY_MATRIX,
      u32(0),
      u32(0),
    ),
    mp4Box(
      BOX_MEDIA,
      mp4FullBox(
        BOX_MEDIA_HEADER,
        0,
        0,
        u32(0),
        u32(0),
        u32(TIMESCALE),
        u32(0),
        u16(0x55c4),
        u16(0),
      ),
      mp4FullBox(
        BOX_HANDLER,
        0,
        0,
        u32(0),
        u32(HANDLER_SOUND),
        zeros(12),
        asciiNull('SoundHandler'),
      ),
      mp4Box(
        BOX_MEDIA_INFO,
        mp4FullBox(BOX_SOUND_MEDIA_HEADER, 0, 0, u16(0), u16(0)),
        mp4Box(
          BOX_DATA_INFO,
          mp4FullBox(
            BOX_DATA_REF,
            0,
            0,
            u32(1),
            mp4FullBox(BOX_DATA_URL, 0, 1),
          ),
        ),
        mp4Box(
          BOX_SAMPLE_TABLE,
          mp4FullBox(
            BOX_SAMPLE_DESC,
            0,
            0,
            u32(1),
            mp4Box(
              BOX_MP4_AUDIO,
              zeros(6),
              u16(1),
              zeros(8),
              u16(1),
              u16(16),
              u16(0),
              u16(0),
              u32(TIMESCALE << 16),
              mp4FullBox(BOX_ELEMENTARY_DESC, 0, 0, AAC_DESC_PAYLOAD),
            ),
          ),
          mp4FullBox(BOX_TIME_TO_SAMPLE, 0, 0, u32(0)),
          mp4FullBox(BOX_SAMPLE_TO_CHUNK, 0, 0, u32(0)),
          mp4FullBox(BOX_SAMPLE_SIZE, 0, 0, u32(0), u32(0)),
          mp4FullBox(BOX_CHUNK_OFFSET, 0, 0, u32(0)),
        ),
      ),
    ),
  );

  const movieExtends = mp4Box(
    BOX_MOVIE_EXTENDS,
    mp4FullBox(
      BOX_TRACK_EXTENDS,
      0,
      0,
      u32(1),
      u32(1),
      u32(VIDEO_FRAME_TICKS),
      u32(0),
      u32(0),
    ),
    mp4FullBox(
      BOX_TRACK_EXTENDS,
      0,
      0,
      u32(2),
      u32(1),
      u32(AUDIO_PACKET_TICKS),
      u32(0),
      u32(0),
    ),
  );

  return new Uint8Array([
    ...fileType,
    ...mp4Box(BOX_MOVIE, movieHeader, videoTrack, audioTrack, movieExtends),
  ]);
}

function buildMuxedMediaFragment(options: {
  sequenceNumber: number;
  startSec: number;
  audioStartTicks?: number;
  frameCount: number;
  audioPacketCount?: number;
}): Uint8Array {
  const { sequenceNumber, startSec, frameCount } = options;
  const videoStartTicks = Math.round(startSec * TIMESCALE);
  const audioStartTicks = options.audioStartTicks ?? videoStartTicks;
  const audioPacketCount =
    options.audioPacketCount ??
    Math.max(
      1,
      Math.round((frameCount * VIDEO_FRAME_TICKS) / AUDIO_PACKET_TICKS),
    );

  const videoPayload: number[] = [];
  const videoRunEntries: number[] = [];
  for (let i = 0; i < frameCount; i++) {
    videoPayload.push(...H264_IDR_SAMPLE);
    videoRunEntries.push(
      ...u32(VIDEO_FRAME_TICKS),
      ...u32(H264_IDR_SAMPLE.length),
    );
  }

  const audioPayload: number[] = [];
  const audioRunEntries: number[] = [];
  for (let i = 0; i < audioPacketCount; i++) {
    audioPayload.push(...AAC_SILENT_PACKET);
    audioRunEntries.push(
      ...u32(AUDIO_PACKET_TICKS),
      ...u32(AAC_SILENT_PACKET.length),
    );
  }

  const buildFragmentBox = (videoOffset: number, audioOffset: number) =>
    mp4Box(
      BOX_MOVIE_FRAGMENT,
      mp4FullBox(BOX_FRAGMENT_HEADER, 0, 0, u32(sequenceNumber)),
      mp4Box(
        BOX_TRACK_FRAGMENT,
        mp4FullBox(BOX_TRACK_FRAG_HEADER, 0, 0x020020, u32(1), u32(0x02000000)),
        mp4FullBox(BOX_DECODE_TIME, 0, 0, u32(videoStartTicks)),
        mp4FullBox(
          BOX_TRACK_RUN,
          0,
          0x000301,
          u32(frameCount),
          u32(videoOffset),
          videoRunEntries,
        ),
      ),
      mp4Box(
        BOX_TRACK_FRAGMENT,
        mp4FullBox(BOX_TRACK_FRAG_HEADER, 0, 0x020020, u32(2), u32(0x02000000)),
        mp4FullBox(BOX_DECODE_TIME, 0, 0, u32(audioStartTicks)),
        mp4FullBox(
          BOX_TRACK_RUN,
          0,
          0x000301,
          u32(audioPacketCount),
          u32(audioOffset),
          audioRunEntries,
        ),
      ),
    );

  const placeholder = buildFragmentBox(0, 0);
  const videoOffset = placeholder.length + 8;
  const audioOffset = videoOffset + videoPayload.length;
  const movieFragment = buildFragmentBox(videoOffset, audioOffset);
  const mediaData = mp4Box(BOX_MEDIA_DATA, videoPayload, audioPayload);

  return new Uint8Array([...movieFragment, ...mediaData]);
}

function concatBytes(a: Uint8Array, b: Uint8Array): Uint8Array {
  const out = new Uint8Array(a.length + b.length);
  out.set(a, 0);
  out.set(b, a.length);
  return out;
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

async function waitForCondition(
  predicate: () => boolean,
  timeoutMs = 2500,
  intervalMs = 15,
  describeState?: () => string,
): Promise<void> {
  const deadline = performance.now() + timeoutMs;
  while (!predicate()) {
    if (performance.now() >= deadline) {
      const detail = describeState ? `: ${describeState()}` : '';
      throw new Error(`Timed out waiting for playback condition${detail}`);
    }
    await sleep(intervalMs);
  }
}

describe('Fmp4Player MSE buffering, jitter pre-roll, and gap recovery', () => {
  const mountedVideos: HTMLVideoElement[] = [];
  const activePlayers: Fmp4Player[] = [];

  function createTestVideo(): HTMLVideoElement {
    const video = document.createElement('video');
    video.muted = true;
    video.playsInline = true;
    document.body.appendChild(video);
    mountedVideos.push(video);
    return video;
  }

  function trackPlayer(player: Fmp4Player): Fmp4Player {
    activePlayers.push(player);
    return player;
  }

  afterEach(() => {
    while (activePlayers.length > 0) {
      activePlayers.pop()?.destroy();
    }
    while (mountedVideos.length > 0) {
      mountedVideos.pop()?.remove();
    }
  });

  it('absorbs bursty fragment arrival jitter via pre-roll cushioning without mid-turn underruns', async () => {
    const init = buildMuxedInitSegment();
    // Fragment 1: 6 frames (250 ms, playable ~195 ms before AAC MDCT tail);
    // Fragment 2 arrives 300 ms later (~375 ms, contiguous video & audio ticks).
    const firstChunk = concatBytes(
      init,
      buildMuxedMediaFragment({
        sequenceNumber: 1,
        startSec: 0,
        frameCount: 6,
        audioPacketCount: 6,
      }),
    );
    const secondChunk = buildMuxedMediaFragment({
      sequenceNumber: 2,
      startSec: (6 * VIDEO_FRAME_TICKS) / TIMESCALE,
      audioStartTicks: 6 * AUDIO_PACKET_TICKS,
      frameCount: 18,
      audioPacketCount: 18,
    });

    // Baseline without pre-roll (preRollMs: 0): starts immediately, exhausts the
    // first fragment (~195 ms) before the 300 ms burst arrives, and fires a mid-turn waiting underrun.
    const unbufferedVideo = createTestVideo();
    let midTurnWaitingWithoutPreRoll = 0;
    let startedWithoutPreRoll = false;
    unbufferedVideo.addEventListener('playing', () => {
      startedWithoutPreRoll = true;
    });
    unbufferedVideo.addEventListener('waiting', () => {
      if (startedWithoutPreRoll && unbufferedVideo.currentTime > 0.08) {
        midTurnWaitingWithoutPreRoll++;
      }
    });

    const unbufferedPlayer = trackPlayer(new Fmp4Player({ preRollMs: 0 }));
    unbufferedPlayer.attach(unbufferedVideo);
    unbufferedPlayer.appendChunk(firstChunk);
    await waitForCondition(() => startedWithoutPreRoll);
    await sleep(300);
    unbufferedPlayer.appendChunk(secondChunk);
    await waitForCondition(
      () => unbufferedVideo.currentTime >= 0.48,
      2500,
      15,
      () =>
        `cur=${unbufferedVideo.currentTime.toFixed(3)} paused=${unbufferedVideo.paused} rs=${unbufferedVideo.readyState} err=${unbufferedVideo.error?.message ?? 'none'} tel=${JSON.stringify(unbufferedPlayer.getTelemetry())}`,
    );
    expect(midTurnWaitingWithoutPreRoll).toBeGreaterThanOrEqual(1);

    // Pre-roll cushion (300 ms): holds playback until the second burst
    // lands, then plays smoothly across the entire turn with 0 mid-turn underruns.
    const cushionedVideo = createTestVideo();
    let midTurnWaitingWithPreRoll = 0;
    let startedWithPreRoll = false;
    cushionedVideo.addEventListener('playing', () => {
      startedWithPreRoll = true;
    });
    cushionedVideo.addEventListener('waiting', () => {
      if (startedWithPreRoll && cushionedVideo.currentTime > 0.08) {
        midTurnWaitingWithPreRoll++;
      }
    });

    const events: Fmp4TelemetryEventKind[] = [];
    let latestSnapshot: Fmp4PlaybackTelemetry | null = null;
    const cushionedPlayer = trackPlayer(
      new Fmp4Player({
        preRollMs: 300,
        maxPreRollWaitMs: 450,
        onTelemetry: (snap, kind) => {
          events.push(kind);
          latestSnapshot = snap;
        },
      }),
    );
    cushionedPlayer.attach(cushionedVideo);
    cushionedPlayer.appendChunk(firstChunk);
    await sleep(60);
    // Still held in pre-roll while only 250 ms (< 300 ms) is buffered.
    expect(cushionedVideo.paused).toBe(true);

    await sleep(220);
    cushionedPlayer.appendChunk(secondChunk);
    await waitForCondition(() => cushionedVideo.currentTime >= 0.48);

    expect(midTurnWaitingWithPreRoll).toBe(0);
    const telemetry = cushionedPlayer.getTelemetry();
    expect(telemetry.chunksAppended).toBe(2);
    expect(telemetry.preRollHoldCount).toBe(1);
    expect(telemetry.lastInterArrivalMs).toBeGreaterThanOrEqual(200);
    expect(telemetry.maxInterArrivalMs).toBeGreaterThanOrEqual(200);
    expect(telemetry.maxQueueDepth).toBeGreaterThanOrEqual(1);
    expect(events).toContain('chunk');
    expect(events).toContain('updateend');
    expect(latestSnapshot).not.toBeNull();
  });

  it('does not micro-seek mid-range when a second buffered range arrives ahead of the playhead', async () => {
    const video = createTestVideo();
    const player = trackPlayer(
      new Fmp4Player({ preRollMs: 120, maxPreRollWaitMs: 120 }),
    );
    player.attach(video);

    // Range 0 covers [0.0s, 0.416s] (10 frames).
    player.appendChunk(
      concatBytes(
        buildMuxedInitSegment(),
        buildMuxedMediaFragment({
          sequenceNumber: 1,
          startSec: 0,
          frameCount: 10,
        }),
      ),
    );
    await waitForCondition(() => !video.paused && video.currentTime >= 0.05);

    // Append Range 1 at [0.60s, 1.016s] while playhead is still early inside Range 0.
    player.appendChunk(
      buildMuxedMediaFragment({
        sequenceNumber: 2,
        startSec: 0.6,
        frameCount: 10,
      }),
    );
    await sleep(30);

    // Playhead must NOT prematurely teleport past the unplayed tail of Range 0.
    expect(video.currentTime).toBeLessThan(0.38);
    expect(player.getTelemetry().gapJumpCount).toBe(0);
    expect(player.getTelemetry().bufferedRanges).toBe(2);

    // Once Range 0 finishes playing to ~0.416s, Fmp4Player steps across the gap into Range 1.
    await waitForCondition(() => video.currentTime >= 0.72);
    expect(player.getTelemetry().gapJumpCount).toBe(1);
  });

  it('jumps cleanly across multi-second inter-turn PTS gaps without freezing', async () => {
    const video = createTestVideo();
    const player = trackPlayer(
      new Fmp4Player({ preRollMs: 150, maxPreRollWaitMs: 150 }),
    );
    player.attach(video);

    // Turn 1: [0.0s, 0.333s] (8 frames; open-MSE AAC clock settles around ~0.27s).
    player.appendChunk(
      concatBytes(
        buildMuxedInitSegment(),
        buildMuxedMediaFragment({
          sequenceNumber: 1,
          startSec: 0,
          frameCount: 8,
        }),
      ),
    );
    player.notifyTurnComplete();
    await waitForCondition(() => video.currentTime >= 0.25);

    // Turn 2 arrives at PTS 5.0s ([5.0s, 5.375s]).
    player.appendChunk(
      buildMuxedMediaFragment({
        sequenceNumber: 2,
        startSec: 5.0,
        frameCount: 9,
      }),
    );
    player.notifyTurnComplete();

    await waitForCondition(() => video.currentTime >= 5.15);
    expect(player.getTelemetry().gapJumpCount).toBe(1);
  });

  it('releases short single-fragment turns immediately on notifyTurnComplete and trims buffer on flushAndAbort', async () => {
    const video = createTestVideo();
    const events: Fmp4TelemetryEventKind[] = [];
    const player = trackPlayer(
      new Fmp4Player({
        preRollMs: 500,
        maxPreRollWaitMs: 3000,
        onTelemetry: (_snap, kind) => events.push(kind),
      }),
    );
    player.attach(video);

    // Short 125 ms single-fragment turn (< 500 ms pre-roll).
    player.appendChunk(
      concatBytes(
        buildMuxedInitSegment(),
        buildMuxedMediaFragment({
          sequenceNumber: 1,
          startSec: 0,
          frameCount: 3,
        }),
      ),
    );
    await waitForCondition(() => player.getTelemetry().bufferedRanges === 1);
    expect(video.paused).toBe(true);

    // Server signals turn_complete -> playback starts immediately without waiting 3s.
    player.notifyTurnComplete();
    await waitForCondition(() => !video.paused, 400);
    expect(events).toContain('preroll_release');
    // Allow the short Turn 1 clip to stall at its tail before Turn 2 arrives.
    await waitForCondition(
      () => video.readyState < HTMLMediaElement.HAVE_FUTURE_DATA,
      1000,
    );

    // Append a long second turn and immediately trigger barge-in flushAndAbort().
    player.appendChunk(
      buildMuxedMediaFragment({
        sequenceNumber: 2,
        startSec: 2.0,
        frameCount: 36, // 1.5s of media
      }),
    );
    await waitForCondition(() => video.currentTime >= 2.05);

    player.flushAndAbort();
    expect(video.paused).toBe(true);
    expect(events).toContain('flush');
    await waitForCondition(
      () => player.getTelemetry().bufferedAheadMs <= 100,
      800,
    );
  });
});
