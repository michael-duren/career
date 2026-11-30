// Sample Napkin API responses, captured from the server for a URL-shortener round. The play-page tests use
// them, and the visual test (tests/visual/pages.spec.ts) serves SAMPLE_VISUAL_ROUND as the current round so
// its screenshots do not depend on a random seed.
import type { NapkinAnswer, NapkinQuestion, NapkinRound, NapkinRoundSummary } from './api';

/** A number step: peak link creations per second. */
export const SAMPLE_QUESTION: NapkinQuestion = {
  index: 0,
  skill: 'peak_rate',
  skillName: 'Peak rate',
  tier: 5,
  kind: 'number',
  answerKind: 'Rate · per second',
  icon: 'rate',
  prompt: 'Peak link creations per second?',
  hint: 'per second',
  unit: 'rate',
  options: [],
  path: null,
  design: null,
};

/** The step after it: reads per second. */
export const SAMPLE_NEXT_QUESTION: NapkinQuestion = {
  ...SAMPLE_QUESTION,
  index: 1,
  skill: 'read_rate',
  skillName: 'Read/write ratio',
  prompt: 'Peak redirects (reads) per second?',
};

/** A latency step with its request path and **emphasis** in the prompt. */
export const SAMPLE_PATH_QUESTION: NapkinQuestion = {
  ...SAMPLE_QUESTION,
  index: 1,
  skill: 'path_latency',
  skillName: 'Request path latency',
  answerKind: 'Time · milliseconds',
  icon: 'clock',
  prompt: 'Server-side latency of a redirect on a cache hit, **same AZ**?',
  hint: 'milliseconds',
  unit: 'ms',
  path: {
    type: 'path',
    hops: [
      { label: 'load balancer → app', icon: 'server' },
      { label: 'read from the cache', icon: 'cache' },
    ],
  },
};

/** A new round on its first step. */
export const SAMPLE_ROUND: NapkinRound = {
  id: 20,
  kind: 'scenario',
  template: 'shortener',
  title: 'Scenario · URL shortener',
  scenario: { id: 'shortener', name: 'URL shortener', sub: 'Create short links, redirect fast.' },
  sheetVersion: '2026',
  startedAt: '2026-11-18T10:25:29Z',
  finishedAt: null,
  stepCount: 9,
  facts: [
    { label: 'New links/day', value: '100M', icon: 'rate' },
    { label: 'Read : write', value: '100:1', icon: 'rate' },
    { label: 'Peak factor', value: '3×', icon: 'rate' },
    { label: 'Plan IDs for', value: '100B', icon: 'id' },
    { label: 'Cache hit rate', value: '95%', icon: 'cache' },
    { label: 'CPU per redirect', value: '1 ms · 16 cores', icon: 'cpu' },
  ],
  steps: [{ question: SAMPLE_QUESTION, reveal: null }],
  summary: null,
};

/** Answering the first step with "2k". */
export const SAMPLE_ANSWER: NapkinAnswer = {
  reveal: {
    index: 0,
    skipped: false,
    score: 86,
    points: 26,
    openBook: false,
    verdict: { text: 'Within 2×', bad: false },
    number: {
      raw: '2k',
      value: 2000,
      valueText: '2k/s',
      truth: 3472.222222222222,
      truthText: '3.47k/s',
      accepted: { lo: 2670.940170940171, hi: 4513.888888888889 },
      exact: false,
    },
    choice: null,
    design: null,
    solution: ['100M ÷ 10⁵ ≈ 1k/s avg', '× 3 ≈ 3.47k/s'],
    know: ['86,400 s/day ≈ 10⁵'],
    visuals: [
      { type: 'scale', value: 2000, truth: 3472.222222222222, full: 1.3, zero: 10, unit: 'rate' },
      {
        type: 'meter',
        value: 3472.222222222222,
        warn: 10000,
        max: 20000,
        unit: 'rate',
        label: 'writes vs one primary',
      },
    ],
  },
  next: SAMPLE_NEXT_QUESTION,
  finished: false,
  summary: null,
};

/** A finished one-step round. */
export const SAMPLE_SUMMARY: NapkinRoundSummary = {
  score: 86,
  xp: 26,
  selfCheck: null,
  openBook: false,
  rows: [
    {
      index: 0,
      skill: 'peak_rate',
      skillName: 'Peak rate',
      score: 86,
      points: 26,
      openBook: false,
      skipped: false,
      selfCheck: false,
    },
  ],
  sketch: {
    type: 'sketch',
    components: [
      { name: 'Database', count: '1 primary + replicas', reason: '3.47k/s writes is light', icon: 'database' },
    ],
  },
};

/** The round the visual test resumes: the first step answered, the latency step up next. */
export const SAMPLE_VISUAL_ROUND: NapkinRound = {
  ...SAMPLE_ROUND,
  steps: [
    { question: SAMPLE_QUESTION, reveal: SAMPLE_ANSWER.reveal },
    { question: SAMPLE_PATH_QUESTION, reveal: null },
  ],
};
