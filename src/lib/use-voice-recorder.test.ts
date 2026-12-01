import { describe, expect, it } from 'vitest';
import { pickRecordingType, toMeter } from './use-voice-recorder';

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
