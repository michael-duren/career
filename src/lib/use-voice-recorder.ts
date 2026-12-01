// The microphone recorder shared by Audio thoughts (src/components/RunningRecorder.tsx) and Napkin's Dictate
// button: MediaRecorder with the first supported mime type, a screen wake lock while recording, the live input
// level, and a stop at the length or size limit. What happens to a finished take is up to the caller.
//
// The recording logic is a plain controller (createVoiceRecorder) over the browser APIs it needs, so tests can
// drive it with fakes; useVoiceRecorder creates one on mount and disposes it on unmount.
import { useCallback, useEffect, useRef, useState } from 'react';

const TICK_MS = 100,
  FLOOR_DB = -60;
// The waveform draws only the latest levels; keep more than any width needs.
const MAX_LEVELS = 400;

/** The recording formats to try, best first: Opus in WebM (Chrome, Firefox), AAC in MP4 (Safari), Opus in Ogg. */
export const RECORDING_TYPES = ['audio/webm;codecs=opus', 'audio/mp4', 'audio/ogg;codecs=opus'] as const;

/** The first of RECORDING_TYPES the browser can record, or undefined to let it choose. */
export function pickRecordingType(supported: (type: string) => boolean): string | undefined {
  return RECORDING_TYPES.find(type => supported(type));
}

/** An input RMS level on a 0–1 scale from -60 dB to 0 dB. */
export const toMeter = (rms: number) =>
  rms <= 0 ? 0 : Math.max(0, Math.min(1, (20 * Math.log10(rms) - FLOOR_DB) / -FLOOR_DB));

// A failed release or close changes nothing for the take: the lock or context is gone either way.
const ignore = () => undefined;

/** A finished recording. */
export interface VoiceTake {
  audio: Blob;
  /** When recording started, in ms since the epoch. */
  startedAt: number;
  /** The take's length, capped at maxMs. */
  durationMs: number;
}

/** What the recorder needs from its page. The callbacks may change between renders. */
export interface VoiceRecorderOptions {
  /** Stop on its own after this long. */
  maxMs: number;
  /** Stop on its own once the recorded data passes this size. */
  maxBytes: number;
  /** Sample the input level for a meter (level and history). */
  meter?: boolean;
  /** Shown when the browser cannot record at all, as outside a secure context. */
  unavailableMessage: string;
  /** Shown when the browser interrupts a take. */
  interruptedMessage: string;
  /** Pass the partial audio of an interrupted take to onTake; otherwise it is dropped. */
  keepInterrupted?: boolean;
  /** Receives every stopped take, including an empty one (audio.size 0); an interrupted one only with keepInterrupted. */
  onTake: (take: VoiceTake) => void;
  /** Receives a recording failure, such as a denied microphone. */
  onError: (message: string) => void;
  /** Receives a non-fatal notice, such as no wake lock. */
  onNotice?: (message: string) => void;
}

/** The recorder's state. */
export interface VoiceRecorderState {
  recording: boolean;
  /** Opening the microphone. */
  starting: boolean;
  /** How long the current (or last) take has run, in ms. */
  elapsed: number;
  /** The latest input level, 0–1 (with meter). */
  level: number;
  /** The latest input levels, newest last; empty while idle (with meter). */
  history: number[];
}

/** The part of a MediaStream the recorder uses. */
export interface StreamLike {
  getTracks(): { stop(): void }[];
}

/** The part of a MediaRecorder the recorder uses. */
export interface RecorderLike {
  readonly state: RecordingState;
  readonly mimeType: string;
  start(timeslice: number): void;
  stop(): void;
}

/** A recorder's events, wired by VoiceRecorderEnv.createRecorder. */
export interface RecorderEvents {
  data(chunk: Blob): void;
  error(): void;
  stop(): void;
}

/** The input level of a stream, 0–1, until closed. */
export interface Meter {
  sample(): number;
  close(): void;
}

/** The browser APIs the recorder uses; a missing one means the browser lacks it. */
export interface VoiceRecorderEnv<S extends StreamLike> {
  getUserMedia?: (() => Promise<S>) | undefined;
  isTypeSupported: (type: string) => boolean;
  createRecorder?: ((stream: S, mimeType: string | undefined, on: RecorderEvents) => RecorderLike) | undefined;
  /** A screen wake lock, or null while the page is hidden. */
  wakeLock?: (() => Promise<{ release(): Promise<void> } | null>) | undefined;
  createMeter?: ((stream: S) => Meter) | undefined;
  vibrate?: (() => void) | undefined;
}

/** A recorder over one VoiceRecorderEnv. */
export interface VoiceRecorderController {
  start(): Promise<void>;
  stop(): void;
  isRecording(): boolean;
  /** Takes the wake lock back after the page was hidden. */
  resume(): void;
  /** Stops a live take and refuses to start another; a take stopped this way still reaches onTake. */
  dispose(): void;
}

/** The recorder's state before anything is recorded. */
export const IDLE: VoiceRecorderState = { recording: false, starting: false, elapsed: 0, level: 0, history: [] };

/** The browser's own APIs, checked when used: mediaDevices is missing outside a secure context. */
export function browserEnv(): VoiceRecorderEnv<MediaStream> {
  return {
    getUserMedia:
      typeof navigator.mediaDevices === 'object' && typeof navigator.mediaDevices.getUserMedia === 'function'
        ? () =>
            navigator.mediaDevices.getUserMedia({
              audio: { noiseSuppression: true, echoCancellation: true, autoGainControl: true },
            })
        : undefined,
    isTypeSupported: type => MediaRecorder.isTypeSupported(type),
    createRecorder:
      typeof MediaRecorder === 'undefined'
        ? undefined
        : (stream, mimeType, on) => {
            const recorder = new MediaRecorder(stream, {
              ...(mimeType ? { mimeType } : {}),
              audioBitsPerSecond: 24000,
            });
            recorder.ondataavailable = event => {
              on.data(event.data);
            };
            recorder.onerror = () => {
              on.error();
            };
            recorder.onstop = () => {
              on.stop();
            };
            return recorder;
          },
    wakeLock:
      'wakeLock' in navigator
        ? async () => (document.visibilityState === 'visible' ? navigator.wakeLock.request('screen') : null)
        : undefined,
    createMeter: stream => {
      const ctx = new AudioContext();
      try {
        const analyser = ctx.createAnalyser();
        ctx.createMediaStreamSource(stream).connect(analyser);
        const samples = new Float32Array(analyser.fftSize);
        return {
          sample: () => {
            analyser.getFloatTimeDomainData(samples);
            return toMeter(Math.sqrt(samples.reduce((sum, v) => sum + v * v, 0) / samples.length));
          },
          close: () => {
            ctx.close().catch(ignore);
          },
        };
      } catch (e) {
        ctx.close().catch(ignore);
        throw e;
      }
    },
    vibrate: 'vibrate' in navigator ? () => navigator.vibrate(50) : undefined,
  };
}

/**
 * createVoiceRecorder records one take at a time through env. options is read when it is needed, so the
 * callbacks can change; emit receives each state change.
 */
export function createVoiceRecorder<S extends StreamLike>(
  env: VoiceRecorderEnv<S>,
  options: () => VoiceRecorderOptions,
  emit: (patch: Partial<VoiceRecorderState>) => void,
): VoiceRecorderController {
  let alive = true,
    starting = false;
  let recorder: RecorderLike | null = null,
    wake: { release(): Promise<void> } | null = null,
    meter: Meter | null = null;
  let timer: ReturnType<typeof setInterval> | undefined;
  let history: number[] = [];
  // A function, not the variable: dispose() flips alive while start() awaits, which narrowing can't see.
  const isAlive = () => alive;
  const update = (patch: Partial<VoiceRecorderState>) => {
    if (alive) emit(patch);
  };
  const stopTracks = (stream: S) => {
    stream.getTracks().forEach(track => {
      track.stop();
    });
  };
  const isRecording = () => recorder?.state === 'recording';
  const release = () => {
    clearInterval(timer);
    timer = undefined;
    wake?.release().catch(ignore);
    wake = null;
    meter?.close();
    meter = null;
    update({ level: 0 });
  };
  const holdScreen = async () => {
    if (!env.wakeLock) return;
    try {
      const lock = await env.wakeLock();
      // The take can end while the request is pending; don't keep the screen on for nothing.
      if (!isRecording()) {
        lock?.release().catch(ignore);
        return;
      }
      wake?.release().catch(ignore);
      wake = lock;
    } catch {
      options().onNotice?.('Screen wake lock unavailable. Keep the screen on while recording.');
    }
  };

  async function start() {
    if (!alive || starting || isRecording()) return;
    starting = true;
    update({ starting: true });
    const { maxMs, maxBytes, unavailableMessage, interruptedMessage, keepInterrupted } = options();
    let stream: S | undefined;
    try {
      if (!env.getUserMedia || !env.createRecorder) throw new Error(unavailableMessage);
      const opened = await env.getUserMedia();
      stream = opened;
      // Left the page while the permission prompt was open: let go of the mic.
      if (!isAlive()) {
        stopTracks(opened);
        return;
      }
      const mimeType = pickRecordingType(env.isTypeSupported);
      const chunks: Blob[] = [];
      const startedAt = Date.now();
      let interrupted = false;
      const next: RecorderLike = env.createRecorder(opened, mimeType, {
        data: chunk => {
          if (chunk.size) chunks.push(chunk);
        },
        error: () => {
          interrupted = true;
          options().onError(interruptedMessage);
          if (next.state !== 'inactive') next.stop();
        },
        stop: () => {
          stopTracks(opened);
          release();
          if (recorder === next) recorder = null;
          history = [];
          // Idle draws a flat line again; the next take starts a fresh trace.
          update({ recording: false, history });
          if (interrupted && !keepInterrupted) return;
          // An empty mimeType would reach the server as application/octet-stream.
          const audio = new Blob(chunks, { type: next.mimeType || (mimeType ?? 'audio/webm') });
          options().onTake({ audio, startedAt, durationMs: Math.min(maxMs, Date.now() - startedAt) });
        },
      });
      recorder = next;
      next.start(1000);
      history = [];
      update({ recording: true, elapsed: 0, history });
      env.vibrate?.();
      await holdScreen();
      // Stop (or leaving the page) can land while the wake lock request is pending; don't meter a finished take.
      if (!isAlive() || next.state === 'inactive') {
        release();
        return;
      }
      if (options().meter && env.createMeter) {
        try {
          meter = env.createMeter(opened);
        } catch {
          /* Recording still works without the meter. */
        }
      }
      timer = setInterval(() => {
        const ms = Date.now() - startedAt;
        update({ elapsed: ms });
        if (meter) {
          const value = meter.sample();
          history = [...history.slice(1 - MAX_LEVELS), value];
          update({ history, level: value });
        }
        if (ms >= maxMs || chunks.reduce((sum, c) => sum + c.size, 0) > maxBytes) {
          if (next.state !== 'inactive') next.stop();
        }
      }, TICK_MS);
    } catch (e) {
      if (stream) stopTracks(stream);
      release();
      if (isAlive()) options().onError(e instanceof Error ? e.message : String(e));
    } finally {
      starting = false;
      update({ starting: false });
    }
  }

  return {
    start,
    stop: () => {
      if (recorder && recorder.state !== 'inactive') recorder.stop();
    },
    isRecording,
    resume: () => {
      if (isRecording()) void holdScreen();
    },
    dispose: () => {
      alive = false;
      if (recorder && recorder.state !== 'inactive') recorder.stop();
      release();
    },
  };
}

/** The recorder's state and controls. */
export interface VoiceRecorder extends VoiceRecorderState {
  start: () => Promise<void>;
  stop: () => void;
  /** Whether a take is being recorded right now, for event handlers that outlive a render. */
  isRecording: () => boolean;
}

/** useVoiceRecorder records one take at a time from the microphone. Leaving the page stops a live take. */
export function useVoiceRecorder(options: VoiceRecorderOptions): VoiceRecorder {
  const [state, setState] = useState<VoiceRecorderState>(IDLE);
  // The latest options, so a take that outlives a render reports to the current callbacks.
  const latest = useRef(options);
  useEffect(() => {
    latest.current = options;
  });
  const controller = useRef<VoiceRecorderController | null>(null);
  useEffect(() => {
    const c = createVoiceRecorder(
      browserEnv(),
      () => latest.current,
      patch => {
        setState(current => ({ ...current, ...patch }));
      },
    );
    controller.current = c;
    // The wake lock is dropped while the page is hidden; take it back on return.
    const visible = () => {
      c.resume();
    };
    document.addEventListener('visibilitychange', visible);
    return () => {
      document.removeEventListener('visibilitychange', visible);
      c.dispose();
      controller.current = null;
    };
  }, []);
  const start = useCallback(async () => {
    await controller.current?.start();
  }, []);
  const stop = useCallback(() => {
    controller.current?.stop();
  }, []);
  const isRecording = useCallback(() => controller.current?.isRecording() ?? false, []);
  return { ...state, start, stop, isRecording };
}
