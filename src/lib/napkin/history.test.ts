import { describe, expect, it } from 'vitest';
import { formatDate, formatTime } from '../format';
import type { NapkinReveal } from './api';
import { designStatusText, replayHref, replayParam, roundFlags, roundWhen } from './history';
import { SAMPLE_DESIGN_STEP, SAMPLE_FAILED_DESIGN, SAMPLE_GRADED_REVEAL, SAMPLE_PENDING_DESIGN } from './samples';

type Design = NonNullable<NapkinReveal['design']>;

function sampleSelfCheck(): Extract<Design, { status: 'self' }> {
  const design = SAMPLE_DESIGN_STEP.reveal?.design;
  if (design?.status !== 'self') throw new Error('sample design reveal is not a self-check');
  return design;
}

function designReveal(design: Design, skipped = false) {
  const reveal = SAMPLE_DESIGN_STEP.reveal;
  if (!reveal) throw new Error('sample design reveal missing');
  return { reveal: { ...reveal, skipped, design }, design };
}

const selfCheck = sampleSelfCheck();
const graded = SAMPLE_GRADED_REVEAL.design;
if (!graded) throw new Error('sample graded reveal missing');

describe('replayParam', () => {
  it.each([
    ['?round=20', 20],
    ['?round=1&x=y', 1],
    ['', null],
    ['?round=', null],
    ['?round=0', null],
    ['?round=-3', null],
    ['?round=2.5', null],
    ['?round=abc', null],
    ['?round=12345678901234567', null],
  ])('%s → %s', (search, want) => {
    expect(replayParam(search)).toBe(want);
  });

  it('reads back what replayHref writes', () => {
    expect(replayParam(new URL(replayHref(42), 'http://x').search)).toBe(42);
  });
});

describe('roundFlags', () => {
  it.each([
    [{ openBook: false, selfCheck: null, score: 80 }, []],
    [{ openBook: true, selfCheck: null, score: 80 }, ['open book']],
    [{ openBook: false, selfCheck: 70, score: 43 }, ['self-check 70']],
    [{ openBook: true, selfCheck: 0, score: null }, ['open book', 'self-check 0', 'preview']],
  ])('%o → %o', (round, want) => {
    expect(roundFlags(round)).toEqual(want);
  });
});

describe('roundWhen', () => {
  it('joins the shared date and 12-hour time formats', () => {
    const iso = '2026-11-17T22:41:10Z';
    expect(roundWhen(iso)).toBe(`${formatDate(iso)} · ${formatTime(iso)}`);
    expect(roundWhen(iso)).toMatch(/^[A-Z][a-z]{2} \d{1,2} · \d{1,2}:\d{2} [AP]M$/);
  });
});

describe('designStatusText', () => {
  it.each([
    [designReveal(selfCheck), 'self-check · not counted'],
    [designReveal({ ...selfCheck, saved: false, selfScore: null }), 'self-check not saved'],
    [designReveal(graded), 'graded by Claude'],
    [designReveal(SAMPLE_PENDING_DESIGN), 'grading…'],
    [designReveal(SAMPLE_FAILED_DESIGN), 'grading failed'],
    [
      designReveal({ ...selfCheck, status: 'shown', text: null, saved: false, selfScore: null, reason: null }, true),
      'shown · not scored',
    ],
    [
      designReveal({ ...selfCheck, status: 'shown', text: null, saved: false, selfScore: null, reason: null }),
      'shown · not scored',
    ],
  ])('%#: %s', ({ reveal, design }, want) => {
    expect(designStatusText(reveal, design)).toBe(want);
  });
});
