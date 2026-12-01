// The microphone recorder shared by Audio thoughts (src/components/RunningRecorder.tsx) and Napkin's Dictate
// button: MediaRecorder with the first supported mime type, a screen wake lock while recording, the live input
// level, and a stop at the length or size limit. What happens to a finished take is up to the caller.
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
  /** Receives every stopped take, including an empty one (audio.size 0). */
  onTake: (take: VoiceTake) => void;
  /** Receives a recording failure, such as a denied microphone. */
  onError: (message: string) => void;
  /** Receives a non-fatal notice, such as no wake lock. */
  onNotice?: (message: string) => void;
}

/** The recorder's state and controls. */
export interface VoiceRecorder {
  recording: boolean;
  /** Opening the microphone. */
  starting: boolean;
  /** How long the current (or last) take has run, in ms. */
  elapsed: number;
  /** The latest input level, 0–1 (with meter). */
  level: number;
  /** The latest input levels, newest last; empty while idle (with meter). */
  history: number[];
  start: () => Promise<void>;
  stop: () => void;
  /** Whether a take is being recorded right now, for event handlers that outlive a render. */
  isRecording: () => boolean;
}

/** useVoiceRecorder records one take at a time from the microphone. Leaving the page stops a live take. */
export function useVoiceRecorder(options: VoiceRecorderOptions): VoiceRecorder {
  const [recording, setRecording] = useState(false),
    [starting, setStarting] = useState(false);
  const [elapsed, setElapsed] = useState(0),
    [level, setLevel] = useState(0);
  const [history, setHistory] = useState<number[]>([]);
  const recorder = useRef<MediaRecorder | null>(null),
    wake = useRef<WakeLockSentinel | null>(null);
  const audioContext = useRef<AudioContext | null>(null),
    timer = useRef<ReturnType<typeof setInterval> | undefined>(undefined);
  const started = useRef(0);
  // The latest options, so a take that outlives a render reports to the current callbacks.
  const latest = useRef(options);
  useEffect(() => {
    latest.current = options;
  });

  // These only touch refs and state setters, so they never change.
  const holdScreen = useCallback(async () => {
    try {
      // Not every browser has a wake lock.
      if (document.visibilityState === 'visible' && 'wakeLock' in navigator)
        wake.current = await navigator.wakeLock.request('screen');
    } catch {
      latest.current.onNotice?.('Screen wake lock unavailable. Keep the screen on while recording.');
    }
  }, []);
  const release = useCallback(() => {
    clearInterval(timer.current);
    void wake.current?.release();
    wake.current = null;
    void audioContext.current?.close();
    audioContext.current = null;
    setLevel(0);
  }, []);
  const stop = useCallback(() => {
    if (recorder.current && recorder.current.state !== 'inactive') recorder.current.stop();
  }, []);
  const isRecording = useCallback(() => recorder.current?.state === 'recording', []);

  const start = useCallback(async () => {
    const { maxMs, maxBytes, meter, unavailableMessage, interruptedMessage } = latest.current;
    setStarting(true);
    let stream: MediaStream | undefined;
    try {
      // mediaDevices is missing outside a secure context.
      if (
        typeof navigator.mediaDevices !== 'object' ||
        typeof navigator.mediaDevices.getUserMedia !== 'function' ||
        typeof MediaRecorder === 'undefined'
      )
        throw new Error(unavailableMessage);
      stream = await navigator.mediaDevices.getUserMedia({
        audio: { noiseSuppression: true, echoCancellation: true, autoGainControl: true },
      });
      const mimeType = pickRecordingType(type => MediaRecorder.isTypeSupported(type));
      const next = new MediaRecorder(stream, { ...(mimeType ? { mimeType } : {}), audioBitsPerSecond: 24000 });
      recorder.current = next;
      const chunks: Blob[] = [];
      const startedAt = Date.now();
      started.current = startedAt;
      next.ondataavailable = event => {
        if (event.data.size) chunks.push(event.data);
      };
      next.onerror = () => {
        latest.current.onError(interruptedMessage);
        if (next.state !== 'inactive') next.stop();
      };
      next.onstop = () => {
        stream?.getTracks().forEach(track => {
          track.stop();
        });
        release();
        setRecording(false);
        // Idle draws a flat line again; the next take starts a fresh trace.
        setHistory([]);
        const audio = new Blob(chunks, { type: next.mimeType || (mimeType ?? 'audio/webm') });
        latest.current.onTake({ audio, startedAt, durationMs: Math.min(maxMs, Date.now() - startedAt) });
      };
      next.start(1000);
      setRecording(true);
      setElapsed(0);
      setHistory([]);
      // Not every browser can vibrate.
      if ('vibrate' in navigator) navigator.vibrate(50);
      await holdScreen();
      // Stop can land while the wake lock request is pending; don't start metering a finished take.
      if (next.state === 'inactive') {
        release();
        return;
      }
      let analyser: AnalyserNode | undefined;
      if (meter) {
        try {
          const ctx = new AudioContext();
          audioContext.current = ctx;
          analyser = ctx.createAnalyser();
          ctx.createMediaStreamSource(stream).connect(analyser);
        } catch {
          /* Recording still works without the meter. */
        }
      }
      const samples = analyser && new Float32Array(analyser.fftSize);
      timer.current = setInterval(() => {
        const ms = Date.now() - started.current;
        setElapsed(ms);
        if (analyser && samples) {
          analyser.getFloatTimeDomainData(samples);
          const rms = Math.sqrt(samples.reduce((sum, v) => sum + v * v, 0) / samples.length),
            value = toMeter(rms);
          setHistory(current => [...current.slice(1 - MAX_LEVELS), value]);
          setLevel(value);
        }
        if (ms >= maxMs || chunks.reduce((sum, c) => sum + c.size, 0) > maxBytes) {
          if (next.state !== 'inactive') next.stop();
        }
      }, TICK_MS);
    } catch (e) {
      stream?.getTracks().forEach(track => {
        track.stop();
      });
      release();
      latest.current.onError(e instanceof Error ? e.message : String(e));
    } finally {
      setStarting(false);
    }
  }, [holdScreen, release]);

  useEffect(() => {
    // The wake lock is dropped while the page is hidden; take it back on return.
    const visible = () => {
      if (recorder.current?.state === 'recording') void holdScreen();
    };
    document.addEventListener('visibilitychange', visible);
    return () => {
      document.removeEventListener('visibilitychange', visible);
      if (recorder.current?.state === 'recording') recorder.current.stop();
      release();
    };
  }, [holdScreen, release]);

  return { recording, starting, elapsed, level, history, start, stop, isRecording };
}
