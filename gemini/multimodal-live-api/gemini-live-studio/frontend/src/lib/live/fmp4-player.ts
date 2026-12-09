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

export type Fmp4TelemetryEventKind =
  | 'chunk'
  | 'updateend'
  | 'waiting'
  | 'stalled'
  | 'seeking'
  | 'playing'
  | 'gap_jump'
  | 'preroll_release'
  | 'flush';

export interface Fmp4PlaybackTelemetry {
  chunksAppended: number;
  waitingCount: number;
  stalledCount: number;
  seekingCount: number;
  gapJumpCount: number;
  preRollHoldCount: number;
  lastInterArrivalMs: number;
  maxInterArrivalMs: number;
  queueDepth: number;
  maxQueueDepth: number;
  bufferedAheadMs: number;
  bufferedRanges: number;
}

export interface Fmp4PlayerCallbacks {
  onFirstChunk?: () => void;
  /** Opt-in callback invoked on playback, buffer, and gap-jump telemetry events. */
  onTelemetry?: (
    snapshot: Fmp4PlaybackTelemetry,
    event: Fmp4TelemetryEventKind,
  ) => void;
  /**
   * Minimum buffered media lead time in milliseconds before starting or jumping
   * into a turn to absorb network and WebSocket fragment jitter (default: 220).
   * Set to 0 to disable pre-roll buffering.
   */
  preRollMs?: number;
  /**
   * Maximum wall-clock wait in milliseconds for `preRollMs` before releasing
   * playback anyway so short single-fragment turns never stall (default: 180).
   */
  maxPreRollWaitMs?: number;
  /**
   * Emit structured telemetry entries via `console.debug` (also enabled in the
   * browser when `localStorage.getItem('ga_debug_fmp4') === '1'`).
   */
  debugTelemetry?: boolean;
}

const DEFAULT_PRE_ROLL_MS = 220;
const DEFAULT_MAX_PRE_ROLL_WAIT_MS = 180;
const RANGE_EDGE_TOLERANCE_SEC = 0.045;
const RANGE_TAIL_STALL_WINDOW_SEC = 0.14;
const SEAM_MERGE_TOLERANCE_SEC = 0.05;
const INTRA_TURN_GAP_CAP_MS = 2000;

/**
 * Framework-agnostic MSE (`MediaSource` / `SourceBuffer`) fMP4 player for
 * Gemini Live avatar video streams. Handles codec negotiation, turn-start
 * jitter pre-roll cushioning, barge-in buffer trimming (`flushAndAbort`),
 * `QuotaExceededError` range eviction, range-aware inter-turn PTS gap jumping,
 * and opt-in playback telemetry.
 */
export class Fmp4Player {
  hasReceivedVideo = false;
  configuredCodec = 'avc1.42C020, mp4a.40.2';

  private readonly callbacks: Fmp4PlayerCallbacks;
  private readonly preRollMs: number;
  private readonly maxPreRollWaitMs: number;

  private videoEl: HTMLVideoElement | null = null;
  private mediaSource: MediaSource | null = null;
  private sourceBuffer: SourceBuffer | null = null;
  private bufferQueue: Uint8Array[] = [];
  private objectUrl: string | null = null;
  private pendingTrimFuture = false;

  private preRollTimer: ReturnType<typeof setTimeout> | null = null;
  private preRollHoldActive = false;
  private preRollBypassed = false;
  private turnEnded = false;
  private isWaitingForData = false;
  private playInFlight = false;

  private chunksAppended = 0;
  private waitingCount = 0;
  private stalledCount = 0;
  private seekingCount = 0;
  private gapJumpCount = 0;
  private preRollHoldCount = 0;
  private lastChunkAtMs: number | null = null;
  private lastInterArrivalMs = 0;
  private maxInterArrivalMs = 0;
  private maxQueueDepth = 0;

  private readonly handleSourceOpen = (): void => {
    this.initSourceBuffer();
  };

  private readonly handleSourceError = (e: Event): void => {
    console.error('MediaSource error:', e);
  };

  private readonly handleSourceBufferUpdateEnd = (): void => {
    this.onSourceBufferUpdateEnd();
  };

  private readonly handleSourceBufferError = (e: Event): void => {
    console.error('SourceBuffer error:', e);
  };

  private readonly handleVideoError = (): void => {
    if (this.videoEl?.error) {
      console.error('HTMLVideoElement error:', this.videoEl.error);
    }
  };

  private readonly handleVideoWaiting = (): void => {
    this.waitingCount++;
    this.isWaitingForData = true;
    this.emitTelemetry('waiting');
    this.syncPlayheadAndPlayback();
  };

  private readonly handleVideoStalled = (): void => {
    this.stalledCount++;
    this.emitTelemetry('stalled');
    this.syncPlayheadAndPlayback();
  };

  private readonly handleVideoSeeking = (): void => {
    this.seekingCount++;
    this.emitTelemetry('seeking');
  };

  private readonly handleVideoSeeked = (): void => {
    this.syncPlayheadAndPlayback();
  };

  private readonly handleVideoPlaying = (): void => {
    this.isWaitingForData = false;
    this.emitTelemetry('playing');
  };

  private readonly handleVideoTimeUpdate = (): void => {
    this.syncPlayheadAndPlayback();
  };

  constructor(callbacks: Fmp4PlayerCallbacks = {}) {
    this.callbacks = callbacks;
    this.preRollMs = Math.max(0, callbacks.preRollMs ?? DEFAULT_PRE_ROLL_MS);
    this.maxPreRollWaitMs = Math.max(
      20,
      callbacks.maxPreRollWaitMs ?? DEFAULT_MAX_PRE_ROLL_WAIT_MS,
    );
  }

  attach(videoEl: HTMLVideoElement): void {
    this.destroy();
    this.hasReceivedVideo = false;
    this.resetTelemetry();
    this.videoEl = videoEl;
    // Manage playback startup explicitly so pre-roll cushioning is not bypassed
    // by browser auto-start on the very first decoded sample.
    this.videoEl.autoplay = false;
    this.videoEl.addEventListener('error', this.handleVideoError);
    this.videoEl.addEventListener('waiting', this.handleVideoWaiting);
    this.videoEl.addEventListener('stalled', this.handleVideoStalled);
    this.videoEl.addEventListener('seeking', this.handleVideoSeeking);
    this.videoEl.addEventListener('seeked', this.handleVideoSeeked);
    this.videoEl.addEventListener('playing', this.handleVideoPlaying);
    this.videoEl.addEventListener('timeupdate', this.handleVideoTimeUpdate);

    this.mediaSource = new MediaSource();
    this.mediaSource.addEventListener('sourceopen', this.handleSourceOpen);
    this.mediaSource.addEventListener('error', this.handleSourceError);
    this.objectUrl = URL.createObjectURL(this.mediaSource);
    this.videoEl.src = this.objectUrl;
  }

  setCodec(codecs: string): void {
    if (!codecs || codecs === this.configuredCodec) return;
    this.configuredCodec = codecs;

    if (
      this.sourceBuffer &&
      typeof this.sourceBuffer.changeType === 'function'
    ) {
      const mimeCodec = `video/mp4; codecs="${codecs}"`;
      if (MediaSource.isTypeSupported(mimeCodec)) {
        try {
          this.sourceBuffer.changeType(mimeCodec);
        } catch (e) {
          console.warn('SourceBuffer.changeType failed:', e);
        }
      }
    }
  }

  appendChunk(chunk: Uint8Array): void {
    if (this.turnEnded) {
      this.turnEnded = false;
      this.preRollBypassed = false;
      this.lastChunkAtMs = null;
    }

    const now = performance.now();
    if (this.lastChunkAtMs !== null) {
      const delta = Math.max(0, now - this.lastChunkAtMs);
      if (delta <= INTRA_TURN_GAP_CAP_MS) {
        this.lastInterArrivalMs = Math.round(delta * 10) / 10;
        if (this.lastInterArrivalMs > this.maxInterArrivalMs) {
          this.maxInterArrivalMs = this.lastInterArrivalMs;
        }
      } else {
        // Treat a quiet gap across turns as a fresh turn boundary.
        this.preRollBypassed = false;
      }
    }
    this.lastChunkAtMs = now;
    this.chunksAppended++;

    this.bufferQueue.push(chunk);
    if (this.bufferQueue.length > this.maxQueueDepth) {
      this.maxQueueDepth = this.bufferQueue.length;
    }

    if (!this.hasReceivedVideo) {
      this.hasReceivedVideo = true;
      this.callbacks.onFirstChunk?.();
    }
    this.emitTelemetry('chunk');
    this.processBufferQueue();
  }

  /**
   * Signals that the model finished emitting chunks for the current turn so any
   * short turn still held in pre-roll starts playing immediately.
   */
  notifyTurnComplete(): void {
    this.turnEnded = true;
    this.lastChunkAtMs = null;
    this.preRollBypassed = true;
    if (this.preRollHoldActive) {
      this.clearPreRollTimer();
      this.preRollHoldActive = false;
      this.emitTelemetry('preroll_release');
    } else {
      this.clearPreRollTimer();
    }
    this.syncPlayheadAndPlayback();
  }

  flushAndAbort(): void {
    this.bufferQueue = [];
    this.pendingTrimFuture = false;
    this.clearPreRollTimer();
    this.preRollHoldActive = false;
    this.preRollBypassed = false;
    this.turnEnded = false;
    this.lastChunkAtMs = null;
    this.isWaitingForData = false;

    if (this.videoEl && !this.videoEl.paused) {
      this.videoEl.pause();
    }

    if (this.sourceBuffer) {
      if (this.sourceBuffer.updating) {
        try {
          this.sourceBuffer.abort();
        } catch (e) {
          console.error('Failed to abort SourceBuffer', e);
        }
      }

      if (this.sourceBuffer.updating) {
        this.pendingTrimFuture = true;
      } else {
        this.trimFutureBufferedMedia();
      }
    }

    this.emitTelemetry('flush');
  }

  getTelemetry(): Fmp4PlaybackTelemetry {
    const buffered = this.sourceBuffer?.buffered ?? null;
    const cur = this.videoEl?.currentTime ?? 0;
    const aheadSec = buffered ? this.computeBufferedAheadAt(buffered, cur) : 0;
    return {
      chunksAppended: this.chunksAppended,
      waitingCount: this.waitingCount,
      stalledCount: this.stalledCount,
      seekingCount: this.seekingCount,
      gapJumpCount: this.gapJumpCount,
      preRollHoldCount: this.preRollHoldCount,
      lastInterArrivalMs: this.lastInterArrivalMs,
      maxInterArrivalMs: this.maxInterArrivalMs,
      queueDepth: this.bufferQueue.length,
      maxQueueDepth: this.maxQueueDepth,
      bufferedAheadMs: Math.round(aheadSec * 1000),
      bufferedRanges: buffered ? buffered.length : 0,
    };
  }

  resetTelemetry(): void {
    this.chunksAppended = 0;
    this.waitingCount = 0;
    this.stalledCount = 0;
    this.seekingCount = 0;
    this.gapJumpCount = 0;
    this.preRollHoldCount = 0;
    this.lastChunkAtMs = null;
    this.lastInterArrivalMs = 0;
    this.maxInterArrivalMs = 0;
    this.maxQueueDepth = 0;
  }

  destroy(): void {
    this.bufferQueue = [];
    this.pendingTrimFuture = false;
    this.clearPreRollTimer();
    this.preRollHoldActive = false;
    this.preRollBypassed = false;
    this.turnEnded = false;
    this.lastChunkAtMs = null;
    this.isWaitingForData = false;
    this.playInFlight = false;

    if (this.sourceBuffer) {
      this.sourceBuffer.removeEventListener(
        'updateend',
        this.handleSourceBufferUpdateEnd,
      );
      this.sourceBuffer.removeEventListener(
        'error',
        this.handleSourceBufferError,
      );
      this.sourceBuffer = null;
    }
    if (this.mediaSource) {
      this.mediaSource.removeEventListener('sourceopen', this.handleSourceOpen);
      this.mediaSource.removeEventListener('error', this.handleSourceError);
      this.mediaSource = null;
    }
    if (this.videoEl) {
      this.videoEl.removeEventListener('error', this.handleVideoError);
      this.videoEl.removeEventListener('waiting', this.handleVideoWaiting);
      this.videoEl.removeEventListener('stalled', this.handleVideoStalled);
      this.videoEl.removeEventListener('seeking', this.handleVideoSeeking);
      this.videoEl.removeEventListener('seeked', this.handleVideoSeeked);
      this.videoEl.removeEventListener('playing', this.handleVideoPlaying);
      this.videoEl.removeEventListener(
        'timeupdate',
        this.handleVideoTimeUpdate,
      );
      this.videoEl.removeAttribute('src');
      this.videoEl.load();
      this.videoEl = null;
    }
    if (this.objectUrl) {
      URL.revokeObjectURL(this.objectUrl);
      this.objectUrl = null;
    }
  }

  private clearPreRollTimer(): void {
    if (this.preRollTimer !== null) {
      clearTimeout(this.preRollTimer);
      this.preRollTimer = null;
    }
  }

  private armPreRollTimer(): void {
    if (this.preRollTimer !== null) return;
    if (!this.preRollHoldActive) {
      this.preRollHoldActive = true;
      this.preRollHoldCount++;
    }
    this.preRollTimer = setTimeout(() => {
      this.preRollTimer = null;
      this.preRollHoldActive = false;
      this.preRollBypassed = true;
      this.emitTelemetry('preroll_release');
      this.syncPlayheadAndPlayback();
    }, this.maxPreRollWaitMs);
  }

  private safePlay(): void {
    if (!this.videoEl || !this.videoEl.paused || this.playInFlight) return;
    const targetVideo = this.videoEl;
    this.playInFlight = true;
    targetVideo
      .play()
      .catch((e) => {
        if (this.videoEl === targetVideo) {
          console.warn('Autoplay wait:', e);
        }
      })
      .finally(() => {
        this.playInFlight = false;
      });
  }

  private isDebugTelemetryEnabled(): boolean {
    if (this.callbacks.debugTelemetry) return true;
    try {
      return (
        typeof localStorage !== 'undefined' &&
        localStorage.getItem('ga_debug_fmp4') === '1'
      );
    } catch {
      return false;
    }
  }

  private emitTelemetry(event: Fmp4TelemetryEventKind): void {
    const debug = this.isDebugTelemetryEnabled();
    if (!this.callbacks.onTelemetry && !debug) return;
    const snapshot = this.getTelemetry();
    this.callbacks.onTelemetry?.(snapshot, event);
    if (debug) {
      console.debug(`[Fmp4Player] ${event}`, snapshot);
    }
  }

  private computeContiguousAheadFromRange(
    buffered: TimeRanges,
    rangeIndex: number,
    anchorSec: number,
  ): number {
    if (rangeIndex < 0 || rangeIndex >= buffered.length) return 0;
    const start = Math.max(anchorSec, buffered.start(rangeIndex));
    let contiguousEnd = buffered.end(rangeIndex);
    for (let j = rangeIndex + 1; j < buffered.length; j++) {
      if (buffered.start(j) - contiguousEnd <= SEAM_MERGE_TOLERANCE_SEC) {
        contiguousEnd = buffered.end(j);
      } else {
        break;
      }
    }
    return Math.max(0, contiguousEnd - start);
  }

  private computeBufferedAheadAt(buffered: TimeRanges, cur: number): number {
    for (let i = 0; i < buffered.length; i++) {
      const start = buffered.start(i);
      const end = buffered.end(i);
      if (cur >= start - SEAM_MERGE_TOLERANCE_SEC && cur <= end) {
        return this.computeContiguousAheadFromRange(buffered, i, cur);
      }
    }
    return 0;
  }

  private trimFutureBufferedMedia(): void {
    if (
      !this.sourceBuffer ||
      this.sourceBuffer.updating ||
      !this.mediaSource ||
      this.mediaSource.readyState !== 'open'
    ) {
      return;
    }
    try {
      const buffered = this.sourceBuffer.buffered;
      if (buffered.length === 0) return;
      const cur = this.videoEl ? this.videoEl.currentTime : 0;
      const bufferedEnd = buffered.end(buffered.length - 1);
      if (bufferedEnd > cur + 0.05) {
        this.sourceBuffer.remove(Math.max(0, cur), Infinity);
      }
    } catch (e) {
      console.warn('Failed to trim future SourceBuffer range:', e);
    }
  }

  private evictOldBufferedMedia(): boolean {
    if (
      !this.sourceBuffer ||
      this.sourceBuffer.updating ||
      !this.mediaSource ||
      this.mediaSource.readyState !== 'open'
    ) {
      return false;
    }
    try {
      const buffered = this.sourceBuffer.buffered;
      if (buffered.length === 0) return false;
      const start = buffered.start(0);
      const cur = this.videoEl ? this.videoEl.currentTime : 0;
      const removeEnd = Math.max(start + 1, cur - 5);
      if (removeEnd > start && removeEnd <= buffered.end(buffered.length - 1)) {
        this.sourceBuffer.remove(start, removeEnd);
        return true;
      }
    } catch (e) {
      console.warn('Failed to evict old SourceBuffer range:', e);
    }
    return false;
  }

  private initSourceBuffer(): void {
    if (
      !this.mediaSource ||
      this.mediaSource.readyState !== 'open' ||
      this.sourceBuffer
    ) {
      return;
    }

    const mimeCodec = `video/mp4; codecs="${this.configuredCodec}"`;
    const fallbackCodec = 'video/mp4; codecs="avc1.42E01E, mp4a.40.2"';

    let targetCodec = mimeCodec;
    if (!MediaSource.isTypeSupported(targetCodec)) {
      console.warn(
        `MIME type ${targetCodec} not supported, falling back to ${fallbackCodec}`,
      );
      targetCodec = fallbackCodec;
    }

    if (MediaSource.isTypeSupported(targetCodec)) {
      try {
        this.sourceBuffer = this.mediaSource.addSourceBuffer(targetCodec);
      } catch (e) {
        console.error('Failed to create SourceBuffer with target codec', e);
        try {
          this.sourceBuffer = this.mediaSource.addSourceBuffer('video/mp4');
        } catch (e2) {
          console.error('All SourceBuffer attempts failed', e2);
        }
      }
    } else {
      console.error('Browser does not support fMP4 video playback');
    }

    if (this.sourceBuffer) {
      this.sourceBuffer.addEventListener(
        'updateend',
        this.handleSourceBufferUpdateEnd,
      );
      this.sourceBuffer.addEventListener('error', this.handleSourceBufferError);
      this.processBufferQueue();
    }
  }

  private onSourceBufferUpdateEnd(): void {
    if (this.pendingTrimFuture) {
      this.pendingTrimFuture = false;
      this.trimFutureBufferedMedia();
      if (this.sourceBuffer?.updating) return;
    }

    this.processBufferQueue();
    this.emitTelemetry('updateend');
    this.syncPlayheadAndPlayback();
  }

  /**
   * Coordinates turn-start pre-roll cushioning and inter-turn PTS gap jumping:
   * - Never seeks while `videoEl.currentTime` still has playable media inside
   *   its current buffered range (eliminating intra-turn micro-seeks when
   *   `buffered.length > 1`).
   * - When stranded in an unbuffered gap or stalled at the end of an exhausted
   *   range with a subsequent range queued, waits until the next range holds at
   *   least `preRollMs` (or `maxPreRollWaitMs` / `notifyTurnComplete` fires)
   *   before advancing `currentTime` to that immediately following range.
   */
  private syncPlayheadAndPlayback(): void {
    if (
      !this.sourceBuffer ||
      !this.videoEl ||
      this.sourceBuffer.buffered.length === 0 ||
      this.videoEl.seeking
    ) {
      return;
    }

    const buffered = this.sourceBuffer.buffered;
    const cur = this.videoEl.currentTime;
    const isPaused = this.videoEl.paused;
    const preRollSec = this.preRollMs / 1000;

    let activeRangeIdx = -1;
    let nextRangeIdx = -1;

    for (let i = 0; i < buffered.length; i++) {
      const start = buffered.start(i);
      const end = buffered.end(i);

      if (cur < start - SEAM_MERGE_TOLERANCE_SEC) {
        nextRangeIdx = i;
        break;
      }

      if (cur <= end + RANGE_EDGE_TOLERANCE_SEC) {
        // Muxed AAC-LC streams hold the final ~1-2 MDCT overlap frames (~50-110 ms)
        // in an open MediaSource, dropping readyState below HAVE_FUTURE_DATA and
        // firing `waiting` slightly before `buffered.end(i)`.
        const stalledAtRangeTail =
          end - cur <= 0.02 ||
          (!isPaused &&
            end - cur <= RANGE_TAIL_STALL_WINDOW_SEC &&
            (this.isWaitingForData ||
              this.videoEl.readyState < HTMLMediaElement.HAVE_FUTURE_DATA));

        if (!stalledAtRangeTail && end - cur > 0.005) {
          activeRangeIdx = i;
        } else if (i + 1 < buffered.length) {
          nextRangeIdx = i + 1;
        }
        break;
      }
    }

    if (activeRangeIdx !== -1) {
      const aheadSec = this.computeContiguousAheadFromRange(
        buffered,
        activeRangeIdx,
        cur,
      );
      if (isPaused) {
        if (aheadSec >= preRollSec || this.preRollBypassed || preRollSec <= 0) {
          this.clearPreRollTimer();
          this.preRollHoldActive = false;
          if (!this.turnEnded) {
            this.preRollBypassed = false;
          }
          this.safePlay();
        } else {
          this.armPreRollTimer();
        }
      } else {
        this.clearPreRollTimer();
        this.preRollHoldActive = false;
        // If a mid-turn underrun engaged Chromium's ~500 ms rebuffer high-water
        // mark and the turn ended with <500 ms of unplayed tail media remaining,
        // nudge currentTime once so the open MediaSource drains the turn's tail.
        if (
          this.turnEnded &&
          this.isWaitingForData &&
          this.videoEl.readyState <= HTMLMediaElement.HAVE_CURRENT_DATA &&
          aheadSec > RANGE_TAIL_STALL_WINDOW_SEC
        ) {
          this.isWaitingForData = false;
          this.videoEl.currentTime = cur;
        }
      }
      return;
    }

    if (nextRangeIdx !== -1) {
      const targetStart = buffered.start(nextRangeIdx);
      const targetAheadSec = this.computeContiguousAheadFromRange(
        buffered,
        nextRangeIdx,
        targetStart,
      );

      if (
        targetAheadSec < preRollSec &&
        !this.preRollBypassed &&
        preRollSec > 0
      ) {
        this.armPreRollTimer();
        return;
      }

      this.clearPreRollTimer();
      this.preRollHoldActive = false;
      if (!this.turnEnded) {
        this.preRollBypassed = false;
      }

      if (Math.abs(cur - targetStart) > 0.01) {
        this.videoEl.currentTime = targetStart;
        this.gapJumpCount++;
        this.isWaitingForData = false;
        this.emitTelemetry('gap_jump');
      }
      if (this.videoEl.paused) {
        this.safePlay();
      }
      return;
    }

    // Playhead has reached the live tail of the final buffered range.
    if (!this.turnEnded) {
      this.preRollBypassed = false;
    }
  }

  private processBufferQueue(): void {
    if (
      this.sourceBuffer &&
      !this.sourceBuffer.updating &&
      this.bufferQueue.length > 0
    ) {
      const chunk = this.bufferQueue.shift()!;
      try {
        this.sourceBuffer.appendBuffer(chunk as unknown as BufferSource);
      } catch (e) {
        if (e instanceof DOMException && e.name === 'QuotaExceededError') {
          this.bufferQueue.unshift(chunk);
          if (!this.evictOldBufferedMedia()) {
            this.bufferQueue.shift();
          }
        } else {
          console.error('Error appending video buffer:', e);
        }
      }
    }
  }
}
