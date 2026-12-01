// The Napkin math API client (docs/napkin/spec.md, "API"; response types in internal/napkin/play/view.go and
// internal/server/napkin.go). Every response is checked with zod here, at the boundary, so the play page
// works with typed values only. A question never carries its answer: that arrives with the reveal.
import { z } from 'zod';
import type { CapacitySketch, NapkinIconName, RequestPath, RevealVisual } from './visuals';

const ICONS = [
  'database',
  'cache',
  'server',
  'cpu',
  'queue',
  'clock',
  'rate',
  'globe',
  'users',
  'connection',
  'wire',
  'id',
  'size',
  'decision',
  'pen',
  'mic',
] as const satisfies readonly NapkinIconName[];

const icon = z.enum(ICONS);
const unit = z.enum(['count', 'rate', 'bytes', 'bitrate', 'ms', 'int']);
const int = z.number().int();

const timedHop = z.object({ label: z.string(), ms: z.number(), icon });
const visual = z.discriminatedUnion('type', [
  z.object({
    type: z.literal('scale'),
    value: z.number(),
    truth: z.number(),
    full: z.number(),
    zero: z.number(),
    unit,
  }),
  z.object({ type: z.literal('stack'), hops: z.array(timedHop), target: z.number().exactOptional() }),
  z.object({ type: z.literal('fan'), shards: int, latency: z.number(), parallel: z.boolean() }),
  z.object({
    type: z.literal('meter'),
    value: z.number(),
    warn: z.number(),
    max: z.number(),
    unit,
    label: z.string(),
  }),
  z.object({ type: z.literal('nodes'), count: int, icon, label: z.string() }),
  z.object({ type: z.literal('duel'), constraints: z.array(z.object({ label: z.string(), nodes: int, icon })) }),
  z.object({ type: z.literal('chars'), length: int, base: int }),
  z.object({ type: z.literal('pipe'), gbps: z.number(), size: z.number() }),
]) satisfies z.ZodType<RevealVisual>;

const requestPath = z.object({
  type: z.literal('path'),
  hops: z.array(z.object({ label: z.string(), icon })),
}) satisfies z.ZodType<RequestPath>;

const sketch = z.object({
  type: z.literal('sketch'),
  components: z.array(z.object({ name: z.string(), count: z.string(), reason: z.string(), icon })),
}) satisfies z.ZodType<CapacitySketch>;

const question = z.object({
  index: int,
  skill: z.string(),
  skillName: z.string(),
  tier: int,
  kind: z.enum(['number', 'int', 'choice', 'design']),
  answerKind: z.string(),
  icon,
  prompt: z.string(),
  hint: z.string(),
  unit: unit.nullable(),
  options: z.array(z.string()),
  path: requestPath.nullable(),
  design: z.object({ chip: z.string(), sketch }).nullable(),
});

const ticks = z.object({ points: z.array(z.string()), flags: z.array(z.string()) });

const reveal = z.object({
  index: int,
  skipped: z.boolean(),
  score: int.nullable(),
  points: int,
  openBook: z.boolean(),
  verdict: z.object({ text: z.string(), bad: z.boolean() }).nullable(),
  number: z
    .object({
      raw: z.string().nullable(),
      value: z.number().nullable(),
      valueText: z.string().nullable(),
      truth: z.number(),
      truthText: z.string(),
      accepted: z.object({ lo: z.number(), hi: z.number() }),
      exact: z.boolean(),
    })
    .nullable(),
  choice: z
    .object({
      options: z.array(z.object({ label: z.string(), correct: z.boolean(), note: z.string() })),
      picked: int.nullable(),
    })
    .nullable(),
  design: z
    .object({
      status: z.enum(['self', 'graded', 'pending', 'failed']),
      text: z.string().nullable(),
      points: z.array(z.object({ id: z.string(), text: z.string(), concept: z.string(), weight: int })),
      flags: z.array(z.object({ id: z.string(), text: z.string() })),
      model: z.string(),
      followUp: z.string(),
      ticks,
      saved: z.boolean(),
      selfScore: int.nullable(),
    })
    .nullable(),
  solution: z.array(z.string()),
  know: z.array(z.string()),
  visuals: z.array(visual),
});

const roundSummary = z.object({
  score: int.nullable(),
  xp: int,
  selfCheck: int.nullable(),
  openBook: z.boolean(),
  rows: z.array(
    z.object({
      index: int,
      skill: z.string(),
      skillName: z.string(),
      score: int.nullable(),
      points: int,
      openBook: z.boolean(),
      skipped: z.boolean(),
      selfCheck: z.boolean(),
    }),
  ),
  sketch: sketch.nullable(),
});

const round = z.object({
  id: int,
  kind: z.enum(['drill', 'scenario']),
  template: z.string(),
  title: z.string(),
  scenario: z.object({ id: z.string(), name: z.string(), sub: z.string() }).nullable(),
  sheetVersion: z.string(),
  startedAt: z.string(),
  finishedAt: z.string().nullable(),
  stepCount: int,
  facts: z.array(z.object({ label: z.string(), value: z.string(), icon })),
  steps: z.array(z.object({ question, reveal: reveal.nullable() })),
  summary: roundSummary.nullable(),
});

const step = z.object({ question, reveal });

const answer = z.object({
  reveal,
  next: question.nullable(),
  finished: z.boolean(),
  summary: roundSummary.nullable(),
});

const progress = z.object({
  xp: int,
  answered: int,
  accuracy: int.nullable(),
  highestTier: int,
  ladder: z.array(
    z.object({
      n: int,
      name: z.string(),
      description: z.string(),
      average: int.nullable(),
      answers: int,
      open: z.boolean(),
    }),
  ),
  weakest: z.array(z.object({ skill: z.string(), name: z.string(), tier: int, icon, score: int, answers: int })),
});

const sheet = z.object({
  version: z.string(),
  groups: z.array(
    z.object({
      name: z.string(),
      icon,
      rows: z.array(z.object({ label: z.string(), value: z.string(), scale: z.string() })),
    }),
  ),
});

const historyRound = z.object({
  id: int,
  kind: z.enum(['drill', 'scenario']),
  template: z.string(),
  title: z.string(),
  startedAt: z.string(),
  finishedAt: z.string().nullable(),
  stepCount: int,
  score: int.nullable(),
  xp: int,
  selfCheck: int.nullable(),
  openBook: z.boolean(),
});

const history = z.object({ rounds: z.array(historyRound), nextOffset: int.nullable() });

/** The schemas, exported for tests that check fixtures against the API's shapes. */
export const napkinSchemas = { question, reveal, round, roundSummary, step, answer, progress, sheet, history };

/** A step as shown before it is answered. */
export type NapkinQuestion = z.infer<typeof question>;
/** An answered step: score, verdict, the truth and everything the reveal draws. */
export type NapkinReveal = z.infer<typeof reveal>;
/** A round: its answered steps, then the next step's question. */
export type NapkinRound = z.infer<typeof round>;
/** A finished round's result. */
export type NapkinRoundSummary = z.infer<typeof roundSummary>;
/** What answering a step returns. */
export type NapkinAnswer = z.infer<typeof answer>;
/** XP, accuracy, the ladder and the weakest skills. */
export type NapkinProgress = z.infer<typeof progress>;
/** The numbers sheet. */
export type NapkinSheet = z.infer<typeof sheet>;
/** A page of finished rounds, newest first; nextOffset is null on the last page. */
export type NapkinHistory = z.infer<typeof history>;
/** One finished round in the history list. */
export type NapkinHistoryRound = z.infer<typeof historyRound>;
/** One step of a round view. */
export type NapkinStep = NapkinRound['steps'][number];
/** An answered design step: your text, the rubric, the model answer and your ticks. */
export type NapkinDesignReveal = NonNullable<NapkinReveal['design']>;
/** The key points and red flags ticked on a design step, by id. */
export type NapkinTicks = z.infer<typeof ticks>;

/** What a round is started from: a drill template ("tier:1", "skill:base_n", "mixed") or a scenario id. */
export interface NapkinTemplate {
  kind: 'drill' | 'scenario';
  template: string;
}

/** An answer to one step: typed text, an option, or Show answer (skip). */
export type NapkinSubmission = ({ raw: string } | { option: number } | { skip: true }) & { openBook: boolean };

/** A failed API call; message is the server's own error text when it sent one. */
export class NapkinApiError extends Error {
  readonly status: number;
  constructor(message: string, status: number) {
    super(message);
    this.name = 'NapkinApiError';
    this.status = status;
  }
}

const errorBody = z.object({ error: z.string() });

async function request<T>(schema: z.ZodType<T>, path: string, body?: unknown): Promise<T> {
  let response: Response;
  try {
    response = await fetch(`/api/napkin/${path}`, {
      cache: 'no-store',
      ...(body === undefined
        ? {}
        : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
    });
  } catch {
    throw new NapkinApiError('Could not reach the server. Check your connection and try again.', 0);
  }
  const value: unknown = await response.json().catch(() => null);
  if (!response.ok) {
    const error = errorBody.safeParse(value);
    throw new NapkinApiError(
      error.success ? error.data.error : `Napkin request failed (${String(response.status)}).`,
      response.status,
    );
  }
  const parsed = schema.safeParse(value);
  if (!parsed.success) throw new NapkinApiError('The server sent an answer this page does not understand.', 502);
  return parsed.data;
}

/** Starts a round and returns it with its first step. */
export const startRound = (template: NapkinTemplate) => request(round, 'rounds', template);

/** The unfinished round, or null when nothing is in progress. */
export const currentRound = async () => (await request(z.object({ round: round.nullable() }), 'rounds/current')).round;

/** The unfinished round, or a new round of template when nothing is in progress. */
export const resumeOrStart = async (template: NapkinTemplate) => (await currentRound()) ?? startRound(template);

/** Round id with its answered steps, then the next one. */
export const readRound = (id: number) => request(round, `rounds/${String(id)}`);

/** Answers step n of round id. */
export const answerStep = (id: number, n: number, submission: NapkinSubmission) =>
  request(answer, `rounds/${String(id)}/steps/${String(n)}`, submission);

/** Stores the ticks on answered design step n of round id; save also stores the self-check score and locks them. */
export const saveTicks = (id: number, n: number, ticked: NapkinTicks & { save: boolean }) =>
  request(step, `rounds/${String(id)}/steps/${String(n)}/ticks`, ticked);

/** XP, accuracy, the ladder and the weakest skills. */
export const loadProgress = () => request(progress, 'summary');

/** The numbers sheet. */
export const loadSheet = () => request(sheet, 'numbers');

/** A page of finished rounds, newest first, starting at offset. */
export const loadHistory = (offset = 0, limit = 20) =>
  request(history, `history?offset=${String(offset)}&limit=${String(limit)}`);

/** The newest finished round, or null when none is finished yet. */
export const lastRound = async () => (await loadHistory(0, 1)).rounds[0] ?? null;
