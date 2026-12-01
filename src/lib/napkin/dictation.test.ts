import { describe, expect, it, vi } from 'vitest';
import { DICTATION_TOO_LATE, dictationClock, insertTranscript, transcriptOutcome } from './dictation';

describe('transcriptOutcome', () => {
  it('announces a transcript the answer took', () => {
    const insert = vi.fn(() => true);
    expect(transcriptOutcome('Cache by region.', insert)).toEqual({ announce: 'Transcript inserted', error: '' });
    expect(insert).toHaveBeenCalledWith('Cache by region.');
  });

  it('does not announce a transcript that arrives after the answer was sent', () => {
    expect(transcriptOutcome('Cache by region.', () => false)).toEqual({ announce: '', error: DICTATION_TOO_LATE });
  });

  it('says so when no speech was heard, without touching the answer', () => {
    const insert = vi.fn(() => true);
    expect(transcriptOutcome('', insert).error).toBe('No speech was heard. Try again, closer to the mic.');
    expect(insert).not.toHaveBeenCalled();
  });
});

describe('dictationClock', () => {
  it('shows minutes and seconds', () => {
    expect(dictationClock(0)).toBe('0:00');
    expect(dictationClock(42_900)).toBe('0:42');
    expect(dictationClock(180_000)).toBe('3:00');
    expect(dictationClock(-5)).toBe('0:00');
  });
});

describe('insertTranscript', () => {
  it.each([
    ['into an empty answer', '', 0, 0, 'Cache by region.', 'Cache by region.', 16],
    ['at the end, after a word', 'Reads dominate.', 15, 15, 'Cache by region.', 'Reads dominate. Cache by region.', 32],
    ['at the cursor mid-text', 'Reads writes', 5, 5, 'outnumber', 'Reads outnumber writes', 15],
    ['after a space, without another', 'Reads ', 6, 6, 'dominate', 'Reads dominate', 14],
    ['in place of a selection', 'Reads xx writes', 6, 8, 'beat', 'Reads beat writes', 10],
    ['trimmed', 'A', 1, 1, '  b  ', 'A b', 3],
  ])('inserts %s', (_, text, start, end, transcript, want, caret) => {
    expect(insertTranscript(text, start, end, transcript, 3000)).toEqual({ text: want, caret, truncated: false });
  });

  it('leaves the answer alone for an empty transcript', () => {
    expect(insertTranscript('Reads', 2, 2, '   ', 3000)).toEqual({ text: 'Reads', caret: 2, truncated: false });
  });

  it('clamps a cursor outside the text', () => {
    expect(insertTranscript('ab', 9, 9, 'c', 3000).text).toBe('ab c');
  });

  it('cuts the transcript to fit the limit', () => {
    expect(insertTranscript('abcdef', 6, 6, 'ghijk', 10)).toEqual({ text: 'abcdef ghi', caret: 10, truncated: true });
    expect(insertTranscript('abcdefghij', 10, 10, 'k', 10)).toEqual({ text: 'abcdefghij', caret: 10, truncated: true });
  });
});
