import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { napkinSchemas, type NapkinAnswer, type NapkinRound } from './api';
import {
  NAPKIN_SCENARIOS,
  advance,
  applyAnswer,
  emphasis,
  isLastStep,
  openRound,
  optionForKey,
  placeholderFor,
  previewAnswer,
  summaryNote,
} from './play';
import { SAMPLE_ANSWER, SAMPLE_QUESTION, SAMPLE_ROUND, SAMPLE_SUMMARY } from './samples';

describe('the sample responses', () => {
  it('match the API schemas', () => {
    expect(napkinSchemas.round.safeParse(SAMPLE_ROUND).success).toBe(true);
    expect(napkinSchemas.answer.safeParse(SAMPLE_ANSWER).success).toBe(true);
  });

  it('reject a question that carries unknown icons', () => {
    expect(napkinSchemas.question.safeParse({ ...SAMPLE_QUESTION, icon: 'rocket' }).success).toBe(false);
  });
});

describe('round flow', () => {
  it('opens on the first unanswered step', () => {
    const game = openRound(SAMPLE_ROUND);
    expect(game.current).toBe(0);
    expect(game.showSummary).toBe(false);
  });

  it('shows the reveal, then moves to the next step', () => {
    const answered = applyAnswer(openRound(SAMPLE_ROUND), 0, SAMPLE_ANSWER);
    expect(answered.current).toBe(0);
    expect(answered.round.steps[0]?.reveal?.score).toBe(86);
    expect(answered.round.steps).toHaveLength(2);
    const moved = advance(answered);
    expect(moved.current).toBe(1);
    expect(moved.round.steps[1]?.reveal).toBeNull();
  });

  it('does not add the next question twice', () => {
    const once = applyAnswer(openRound(SAMPLE_ROUND), 0, SAMPLE_ANSWER);
    expect(applyAnswer(once, 0, SAMPLE_ANSWER).round.steps).toHaveLength(2);
  });

  it('goes to the summary after the last step', () => {
    const round: NapkinRound = { ...SAMPLE_ROUND, stepCount: 1 };
    const finished: NapkinAnswer = { ...SAMPLE_ANSWER, next: null, finished: true, summary: SAMPLE_SUMMARY };
    const game = applyAnswer(openRound(round), 0, finished);
    expect(isLastStep(game, 0)).toBe(true);
    expect(advance(game).showSummary).toBe(true);
  });

  it('stays on an answered last step while the summary is missing', () => {
    const round: NapkinRound = { ...SAMPLE_ROUND, stepCount: 1 };
    const game = applyAnswer(openRound(round), 0, { ...SAMPLE_ANSWER, next: null });
    expect(advance(game)).toEqual(game);
  });

  it('opens a finished round on its summary', () => {
    const answered = applyAnswer(openRound(SAMPLE_ROUND), 0, { ...SAMPLE_ANSWER, next: null });
    const finished: NapkinRound = { ...answered.round, summary: SAMPLE_SUMMARY };
    expect(openRound(finished).showSummary).toBe(true);
  });
});

describe('emphasis', () => {
  it.each([
    ['plain', [{ text: 'plain', strong: false }]],
    [
      'Peak for **50M** links/day?',
      [
        { text: 'Peak for ', strong: false },
        { text: '50M', strong: true },
        { text: ' links/day?', strong: false },
      ],
    ],
    [
      '**a** and **b**',
      [
        { text: 'a', strong: true },
        { text: ' and ', strong: false },
        { text: 'b', strong: true },
      ],
    ],
    ['an ** unpaired mark', [{ text: 'an ** unpaired mark', strong: false }]],
    ['<b>not html</b>', [{ text: '<b>not html</b>', strong: false }]],
  ])('splits %j', (text, want) => {
    expect(emphasis(text)).toEqual(want);
  });
});

describe('the answer field', () => {
  it('previews what was typed in the question unit', () => {
    expect(previewAnswer('1.2k', SAMPLE_QUESTION)).toEqual({ ok: true, text: '= 1.2k/s' });
    expect(previewAnswer('400 GB', SAMPLE_QUESTION)).toEqual({
      ok: false,
      text: 'That looks like bytes; this answer is a count',
    });
    expect(previewAnswer('  ', SAMPLE_QUESTION)).toBeNull();
  });

  it('says how a bare bitrate was read', () => {
    expect(previewAnswer('25', { ...SAMPLE_QUESTION, unit: 'bitrate' })).toEqual({
      ok: true,
      text: '= 25 Gbps (read as Gbps)',
    });
  });

  it('rounds a whole-number preview', () => {
    expect(previewAnswer('6.6', { ...SAMPLE_QUESTION, kind: 'int', unit: 'int' })).toEqual({ ok: true, text: '= 7' });
  });

  it('picks a placeholder per unit', () => {
    expect(placeholderFor({ ...SAMPLE_QUESTION, unit: 'bytes' })).toBe('e.g. 400 GB');
    expect(placeholderFor({ ...SAMPLE_QUESTION, unit: 'ms' })).toBe('e.g. 25 ms');
    expect(placeholderFor(SAMPLE_QUESTION)).toBe('e.g. 1.2k, 3e5, 35k');
  });
});

describe('optionForKey', () => {
  it.each([
    ['1', 0],
    ['2', 1],
    ['3', 2],
    ['a', 0],
    ['B', 1],
    ['c', 2],
    ['4', null],
    ['d', null],
    ['Enter', null],
  ])('maps %s to %s', (key, want) => {
    expect(optionForKey(key, 3)).toBe(want);
  });

  it('ignores keys past the options shown', () => {
    expect(optionForKey('3', 2)).toBeNull();
  });
});

it('words the summary note by score', () => {
  expect(summaryNote(null)).toContain('Previewed');
  expect(summaryNote(90)).toContain('Climb a tier');
  expect(summaryNote(70)).toContain('Close');
  expect(summaryNote(20)).toContain('practice drills');
});

it('lists the scenarios internal/napkin/scenarios/scenarios.go registers, in order', () => {
  const source = readFileSync(new URL('../../../internal/napkin/scenarios/scenarios.go', import.meta.url), 'utf8');
  const registered = [...source.matchAll(/\{ID: "([^"]+)", Name: "([^"]+)", Sub: "([^"]+)"/g)].map(m => ({
    id: m[1],
    name: m[2],
    sub: m[3],
  }));
  expect(registered.length).toBeGreaterThan(0);
  expect(NAPKIN_SCENARIOS).toEqual(registered);
});
