import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { z } from 'zod';
import { napkinDictationSchemas, napkinSchemas } from './api';
import { selfCheckScore, tickComparison } from './play';
import { SAMPLE_EMPTY_PROGRESS } from './samples';

// Real API responses, written by the Go test TestNapkinResponsesFixture (internal/server). Each must
// pass the schema the play page reads it with, so the client and the server cannot drift apart.
const responses = z
  .record(z.string(), z.unknown())
  .parse(
    JSON.parse(
      readFileSync(new URL('../../../internal/server/testdata/napkin_responses.json', import.meta.url), 'utf8'),
    ),
  );

const current = z.object({ round: napkinSchemas.round.nullable() });

const SCHEMAS: Record<string, z.ZodType> = {
  startDrill: napkinSchemas.round,
  startScenario: napkinSchemas.round,
  current,
  answer: napkinSchemas.answer,
  finished: napkinSchemas.answer,
  ticks: napkinSchemas.step,
  scenarioRound: napkinSchemas.round,
  drillRound: napkinSchemas.round,
  progress: napkinSchemas.progress,
  numbers: napkinSchemas.sheet,
  history: napkinSchemas.history,
  pending: napkinSchemas.step,
  graded: napkinSchemas.step,
  failed: napkinSchemas.step,
  settings: napkinSchemas.settings,
  dictationStatus: napkinDictationSchemas.dictationStatus,
  dictation: napkinDictationSchemas.dictation,
};

describe('internal/server/testdata/napkin_responses.json', () => {
  it('holds exactly the responses checked here', () => {
    expect(Object.keys(responses).sort()).toEqual(Object.keys(SCHEMAS).sort());
  });

  for (const [name, schema] of Object.entries(SCHEMAS)) {
    it(`${name} matches its schema`, () => {
      const parsed = schema.safeParse(responses[name]);
      expect(parsed.error?.issues ?? []).toEqual([]);
    });

    // zod objects drop keys they do not know, so a field the server adds would pass the check above
    // unseen. Parsing must give back the response whole.
    it(`${name} has no field its schema does not know`, () => {
      expect(schema.parse(responses[name])).toStrictEqual(responses[name]);
    });
  }

  it('keeps the empty progress the visual shots serve in step with the server', () => {
    const served = napkinSchemas.progress.parse(responses.progress);
    expect(napkinSchemas.progress.parse(SAMPLE_EMPTY_PROGRESS)).toStrictEqual(SAMPLE_EMPTY_PROGRESS);
    expect(SAMPLE_EMPTY_PROGRESS.ladder.map(({ n, name, description }) => ({ n, name, description }))).toEqual(
      served.ladder.map(({ n, name, description }) => ({ n, name, description })),
    );
  });

  it('catches a field the schema does not know', () => {
    const round = z.object({ round: z.record(z.string(), z.unknown()) }).parse(responses.current).round;
    const extra = { ...round, addedByServer: true };
    expect(napkinSchemas.round.parse(extra)).not.toStrictEqual(extra);
  });

  it('answers with a reveal and the next question, then finishes with a summary and sketch', () => {
    const first = napkinSchemas.answer.parse(responses.answer);
    expect(first.next).not.toBeNull();
    expect(first.reveal.visuals.length).toBeGreaterThan(0);
    const last = napkinSchemas.answer.parse(responses.finished);
    expect(last.finished).toBe(true);
    expect(last.summary?.sketch?.components.length).toBeGreaterThan(0);
  });

  it('saves a self-check with the score the live score shows, kept apart from the average', () => {
    const saved = napkinSchemas.step.parse(responses.ticks);
    const design = saved.reveal.design;
    if (!design) throw new Error('the ticks response has no design reveal');
    if (design.status !== 'self') throw new Error(`the ticks response is ${design.status}, not a self-check`);
    // The fixture server has no API key, so the answer was left to the self-check for that reason.
    expect(design.reason).toBe('no_key');
    expect(design.saved).toBe(true);
    expect(design.selfScore).toBe(selfCheckScore(design, design.ticks));
    const round = napkinSchemas.round.parse(responses.scenarioRound);
    expect(round.summary?.selfCheck).toBe(design.selfScore);
    expect(round.summary?.rows.at(-1)?.selfCheck).toBe(true);
    expect(round.summary?.rows.filter(row => row.selfCheck)).toHaveLength(1);
  });

  it('lists finished rounds newest first, each with its score and XP', () => {
    const page = napkinSchemas.history.parse(responses.history);
    expect(page.rounds.map(round => round.kind)).toEqual(['drill', 'scenario']);
    expect(page.rounds.every(round => round.finishedAt !== null && round.xp > 0)).toBe(true);
    expect(page.nextOffset).toBeNull();
  });

  it('replays a finished round with every reveal', () => {
    for (const name of ['scenarioRound', 'drillRound']) {
      const round = napkinSchemas.round.parse(responses[name]);
      expect(round.steps).toHaveLength(round.stepCount);
      expect(round.steps.every(step => step.reveal !== null)).toBe(true);
      expect(round.summary).not.toBeNull();
    }
  });

  it('hides the model answer while Claude grades, then shows the grade with the score computed on the server', () => {
    const pending = napkinSchemas.step.parse(responses.pending).reveal;
    if (pending.design?.status !== 'pending') throw new Error('the pending response is not pending');
    expect(pending.design.model).toBeNull();
    expect(pending.score).toBeNull();
    const graded = napkinSchemas.step.parse(responses.graded).reveal;
    if (graded.design?.status !== 'graded') throw new Error('the graded response is not graded');
    expect(graded.score).toBe(25);
    expect(graded.points).toBe(8);
    expect(graded.design.model).not.toBe('');
    expect(graded.design.ticks).toEqual(pending.design.ticks);
    expect(tickComparison(graded.design.ticks, graded.design.grade)).toBe('You ticked 2 · Claude found 2');
  });

  it('reports a failed grade with its redacted error', () => {
    const failed = napkinSchemas.step.parse(responses.failed).reveal;
    if (failed.design?.status !== 'failed') throw new Error('the failed response is not failed');
    expect(failed.design.error).toContain('Anthropic API returned 500');
  });
});
