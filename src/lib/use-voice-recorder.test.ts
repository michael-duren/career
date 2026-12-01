import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  createVoiceRecorder,
  pickRecordingType,
  toMeter,
  type RecorderEvents,
  type RecorderLike,
  type VoiceRecorderEnv,
  type VoiceRecorderOptions,
  type VoiceTake,
} from './use-voice-recorder';

describe('useVoiceRecorder helpers', () => {
  it('records the first supported type, best first', () => {
    expect(pickRecordingType(type => type !== 'audio/webm;codecs=opus')).toBe('audio/mp4');
    expect(pickRecordingType(() => true)).toBe('audio/webm;codecs=opus');
    expect(pickRecordingType(() => false)).toBeUndefined();
  });

  it('maps input levels from -60 dB to 0 dB onto 0–1', () => {
    expect(toMeter(0)).toBe(0);
    expect(toMeter(1)).toBe(1);
    expect(toMeter(0.001)).toBe(0);
    expect(toMeter(Math.pow(10, -30 / 20))).toBeCloseTo(0.5);
  });
});

/** A fake microphone track and stream. */
class FakeStream {
  stopped = 0;
  getTracks() {
    return [
      {
        stop: () => {
          this.stopped++;
        },
      },
    ];
  }
}

/** A fake MediaRecorder: stop() fires the stop event, as the browser does (asynchronously there). */
class FakeRecorder implements RecorderLike {
  state: RecordingState = 'inactive';
  readonly mimeType: string;
  constructor(
    readonly on: RecorderEvents,
    mimeType: string,
  ) {
    this.mimeType = mimeType;
  }
  start() {
    this.state = 'recording';
  }
  stop() {
    this.state = 'inactive';
    this.on.data(new Blob(['opus']));
    this.on.stop();
  }
}

/** A fake env whose getUserMedia waits until the test opens the mic. */
function fakeEnv(mimeType = 'audio/webm;codecs=opus') {
  const stream = new FakeStream();
  const recorders: FakeRecorder[] = [];
  const { promise: opened, resolve: openMic } = Promise.withResolvers<FakeStream>();
  const env: VoiceRecorderEnv<FakeStream> = {
    getUserMedia: () => opened,
    isTypeSupported: () => true,
    createRecorder: (_stream, _type, on) => {
      const recorder = new FakeRecorder(on, mimeType);
      recorders.push(recorder);
      return recorder;
    },
  };
  return {
    env,
    stream,
    recorders,
    openMic: () => {
      openMic(stream);
    },
  };
}

function fakeOptions(maxMs = 180_000) {
  const takes: VoiceTake[] = [];
  const errors: string[] = [];
  const options: VoiceRecorderOptions = {
    maxMs,
    maxBytes: 3 << 20,
    unavailableMessage: 'unavailable',
    interruptedMessage: 'interrupted',
    onTake: take => {
      takes.push(take);
    },
    onError: message => {
      errors.push(message);
    },
  };
  return { options, takes, errors };
}

describe('createVoiceRecorder', () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it('lets go of the mic and never records when the page leaves during the permission prompt', async () => {
    const { env, stream, recorders, openMic } = fakeEnv();
    const { options, takes, errors } = fakeOptions();
    const emitted: unknown[] = [];
    const recorder = createVoiceRecorder(
      env,
      () => options,
      patch => emitted.push(patch),
    );
    const started = recorder.start();
    recorder.dispose();
    const before = emitted.length;
    openMic();
    await started;
    expect(stream.stopped).toBe(1);
    expect(recorders).toHaveLength(0);
    expect(recorder.isRecording()).toBe(false);
    expect(takes).toEqual([]);
    expect(errors).toEqual([]);
    expect(emitted).toHaveLength(before);
  });

  it('ignores a second start while the first is opening the mic', async () => {
    const { env, recorders, openMic } = fakeEnv();
    const { options } = fakeOptions();
    const recorder = createVoiceRecorder(env, () => options, vi.fn());
    const first = recorder.start();
    const second = recorder.start();
    openMic();
    await Promise.all([first, second]);
    expect(recorders).toHaveLength(1);
    await recorder.start();
    expect(recorders).toHaveLength(1);
  });

  it('passes on the partial audio of an interrupted take with keepInterrupted', async () => {
    const { env, stream, recorders, openMic } = fakeEnv();
    const { options, takes, errors } = fakeOptions();
    const keep = { ...options, keepInterrupted: true };
    const recorder = createVoiceRecorder(env, () => keep, vi.fn());
    openMic();
    await recorder.start();
    recorders[0]?.on.error();
    expect(errors).toEqual(['interrupted']);
    expect(takes).toHaveLength(1);
    expect(takes[0]?.audio.size).toBeGreaterThan(0);
    expect(recorder.isRecording()).toBe(false);
    expect(stream.stopped).toBe(1);
  });

  it('drops a take the browser interrupted instead of passing on the partial audio', async () => {
    const { env, stream, recorders, openMic } = fakeEnv();
    const { options, takes, errors } = fakeOptions();
    const recorder = createVoiceRecorder(env, () => options, vi.fn());
    openMic();
    await recorder.start();
    expect(recorder.isRecording()).toBe(true);
    recorders[0]?.on.error();
    expect(errors).toEqual(['interrupted']);
    expect(takes).toEqual([]);
    expect(recorder.isRecording()).toBe(false);
    expect(stream.stopped).toBe(1);
  });

  it('stops on its own at maxMs and passes on the take', async () => {
    const { env, stream, openMic } = fakeEnv();
    const { options, takes } = fakeOptions(3000);
    const recorder = createVoiceRecorder(env, () => options, vi.fn());
    openMic();
    await recorder.start();
    vi.advanceTimersByTime(2900);
    expect(recorder.isRecording()).toBe(true);
    vi.advanceTimersByTime(200);
    expect(recorder.isRecording()).toBe(false);
    expect(takes).toHaveLength(1);
    expect(takes[0]?.durationMs).toBe(3000);
    expect(takes[0]?.audio.type).toBe('audio/webm;codecs=opus');
    expect(stream.stopped).toBe(1);
  });

  it('labels the audio WebM when the browser reports an empty mime type', async () => {
    const { env, openMic } = fakeEnv('');
    const { options, takes } = fakeOptions();
    const recorder = createVoiceRecorder(env, () => options, vi.fn());
    openMic();
    await recorder.start();
    recorder.stop();
    expect(takes[0]?.audio.type).toBe('audio/webm;codecs=opus');
    const { env: bare, openMic: open } = fakeEnv('');
    bare.isTypeSupported = () => false;
    const plain = createVoiceRecorder(bare, () => options, vi.fn());
    open();
    await plain.start();
    plain.stop();
    expect(takes[1]?.audio.type).toBe('audio/webm');
  });

  it('says so when the browser cannot record', async () => {
    const { options, errors } = fakeOptions();
    const recorder = createVoiceRecorder<FakeStream>({ isTypeSupported: () => true }, () => options, vi.fn());
    await recorder.start();
    expect(errors).toEqual(['unavailable']);
  });
});
