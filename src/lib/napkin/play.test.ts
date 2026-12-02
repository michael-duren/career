import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { napkinSchemas, type NapkinAnswer, type NapkinRound } from './api';
import {
  DESIGN_MAX_CHARS,
  DESIGN_TIMER_MS,
  NAPKIN_SCENARIOS,
  RED_FLAG_PENALTY,
  advance,
  applyAnswer,
  applyReveal,
  emphasis,
  fallbackText,
  gradePending,
  holdText,
  isLastStep,
  openRound,
  optionForKey,
  placeholderFor,
  previewAnswer,
  selfCheckScore,
  summaryNote,
  summaryPending,
  tickComparison,
  timerText,
  toggleTick,
} from './play';
import {
  SAMPLE_ANSWER,
  SAMPLE_DESIGN_REVEAL,
  SAMPLE_DESIGN_ROUND,
  SAMPLE_GRADE,
  SAMPLE_GRADED_REVEAL,
  SAMPLE_PENDING_DESIGN,
  SAMPLE_QUESTION,
  SAMPLE_ROUND,
  SAMPLE_SUMMARY,
} from './samples';

function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('sample value missing');
  return value;
}

it('rejects a question that carries an unknown icon', () => {
  expect(napkinSchemas.question.safeParse({ ...SAMPLE_QUESTION, icon: 'rocket' }).success).toBe(false);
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

describe('the design step', () => {
  const sample = must(SAMPLE_DESIGN_REVEAL.design);
  if (sample.status !== 'self') throw new Error('the sample design reveal is not a self-check');
  const design = sample;

  it('scores the self-check live: ticked weights minus 10 per red flag, floor 0', () => {
    expect(selfCheckScore(design, { points: [], flags: [] })).toBe(0);
    expect(selfCheckScore(design, design.ticks)).toBe(25 + 20 - 10);
    expect(selfCheckScore(design, { points: design.points.map(point => point.id), flags: [] })).toBe(100);
    expect(
      selfCheckScore(design, { points: ['read_path'], flags: ['write_queue', 'one_region', 'shards_writes'] }),
    ).toBe(0);
    // Repeats and ids the rubric does not have add nothing, as on the server.
    expect(selfCheckScore(design, { points: ['read_path', 'read_path', 'bogus'], flags: ['bogus'] })).toBe(25);
  });

  it('toggles a tick, keeping the order and no repeats', () => {
    expect(toggleTick(['a'], 'b', true)).toEqual(['a', 'b']);
    expect(toggleTick(['a', 'b'], 'b', true)).toEqual(['a', 'b']);
    expect(toggleTick(['a', 'b'], 'a', false)).toEqual(['b']);
  });

  it('reads the timer as m:ss, then "time · wrap up"', () => {
    expect(timerText(DESIGN_TIMER_MS)).toBe('3:00');
    expect(timerText(DESIGN_TIMER_MS - 250)).toBe('3:00');
    expect(timerText(DESIGN_TIMER_MS - 1000)).toBe('2:59');
    expect(timerText(29_100)).toBe('0:30');
    expect(timerText(1)).toBe('0:01');
    expect(timerText(0)).toBe('time · wrap up');
    expect(timerText(-5)).toBe('time · wrap up');
  });

  it('replaces a saved reveal and the summary it changes', () => {
    const game = openRound(SAMPLE_DESIGN_ROUND);
    expect(game.current).toBe(1);
    expect(game.showSummary).toBe(false);
    const saved = { ...SAMPLE_DESIGN_REVEAL, design: { ...design, saved: true, selfScore: 35 } };
    const summary = { ...SAMPLE_SUMMARY, selfCheck: 35 };
    const updated = applyReveal(game, 1, saved, summary);
    expect(updated.round.steps[1]?.reveal?.design?.selfScore).toBe(35);
    expect(updated.round.steps[0]).toBe(game.round.steps[0]);
    expect(updated.round.summary?.selfCheck).toBe(35);
    expect(updated.current).toBe(1);
    expect(applyReveal(updated, 1, saved).round.summary?.selfCheck).toBe(35);
  });

  it('keeps the answer limit and red-flag penalty the server uses', () => {
    const grade = readFileSync(new URL('../../../internal/napkin/play/grade.go', import.meta.url), 'utf8');
    expect(grade).toMatch(new RegExp(`MaxDesignAnswer = ${String(DESIGN_MAX_CHARS)}\\b`));
    const scenario = readFileSync(new URL('../../../internal/napkin/scenarios/design.go', import.meta.url), 'utf8');
    expect(scenario).toMatch(new RegExp(`RedFlagPenalty = ${String(RED_FLAG_PENALTY)}\\b`));
  });
});

describe('Claude grading', () => {
  it('says why a design answer is self-checked', () => {
    expect(fallbackText('off')).toBe('AI grading is off · check yourself');
    expect(fallbackText('no_key')).toBe('AI grading needs an API key · check yourself');
    expect(fallbackText('limit')).toBe("Today's AI grading limit is used up · check yourself");
  });

  it('says why a grade waits', () => {
    expect(holdText('paused')).toContain('paused');
    expect(holdText('paused', 'Anthropic API returned 401')).toContain('every answer: Anthropic API returned 401.');
    expect(holdText('paused', 'Anthropic API returned 401')).not.toContain('retries on its own');
    expect(holdText('paused', 'Anthropic API returned 401.')).not.toContain('..');
    expect(holdText('limit')).toContain('tomorrow');
    expect(holdText('off')).toContain('Napkin settings');
    expect(holdText('no_key')).toContain('ANTHROPIC_API_KEY');
  });

  it('compares your ticks with the key points Claude found (hit or partial)', () => {
    expect(tickComparison({ points: ['a', 'b', 'c', 'd', 'e'], flags: ['x'] }, SAMPLE_GRADE)).toBe(
      'You ticked 5 · Claude found 3',
    );
  });

  it('knows when a step or a summary waits on a grade', () => {
    expect(gradePending({ ...SAMPLE_DESIGN_REVEAL, design: SAMPLE_PENDING_DESIGN })).toBe(true);
    expect(gradePending(SAMPLE_GRADED_REVEAL)).toBe(false);
    expect(gradePending(SAMPLE_ANSWER.reveal)).toBe(false);
    expect(gradePending(null)).toBe(false);
    expect(summaryPending(SAMPLE_SUMMARY)).toBe(false);
    const row = { ...must(SAMPLE_SUMMARY.rows[0]), pending: true };
    expect(summaryPending({ ...SAMPLE_SUMMARY, rows: [row] })).toBe(true);
    expect(summaryPending(null)).toBe(false);
  });

  it('keeps the samples valid API shapes', () => {
    for (const reveal of [
      SAMPLE_DESIGN_REVEAL,
      SAMPLE_GRADED_REVEAL,
      { ...SAMPLE_DESIGN_REVEAL, design: SAMPLE_PENDING_DESIGN },
    ]) {
      expect(napkinSchemas.reveal.safeParse(reveal).error?.issues ?? []).toEqual([]);
    }
  });
});
