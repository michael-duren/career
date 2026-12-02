// Sample Napkin API responses, captured from the server for a URL-shortener round. The play-page tests use
// them, and the visual test (tests/visual/pages.spec.ts) serves SAMPLE_VISUAL_ROUND, SAMPLE_DESIGN_ROUND and
// SAMPLE_GRADED_ROUND as the current round so its screenshots do not depend on a random seed; it serves
// SAMPLE_HISTORY and SAMPLE_REPLAY_ROUND to /napkin/history and Home the same way, and SAMPLE_EMPTY_PROGRESS
// as /api/napkin/summary so the rail does not depend on what the server has stored.
import type {
  NapkinAnswer,
  NapkinDesignReveal,
  NapkinGrade,
  NapkinHistory,
  NapkinProgress,
  NapkinQuestion,
  NapkinReveal,
  NapkinRound,
  NapkinRoundSummary,
  NapkinStep,
} from './api';
import type { CapacitySketch } from './visuals';

/** The progress of a workspace with no answers: tier 1 open, no XP, no weakest skills. */
export const SAMPLE_EMPTY_PROGRESS: NapkinProgress = {
  xp: 0,
  answered: 0,
  accuracy: null,
  highestTier: 1,
  ladder: [
    {
      n: 1,
      name: 'Units',
      description: 'Base-N lengths, bytes, per-second, bits on the wire',
      average: null,
      answers: 0,
      open: true,
    },
    {
      n: 2,
      name: 'Rates',
      description: 'Users to requests/s, peaks, reads, bandwidth, connections',
      average: null,
      answers: 0,
      open: false,
    },
    {
      n: 3,
      name: 'Latency',
      description: 'Hop costs, fan-out, budgets, when a cache actually helps',
      average: null,
      answers: 0,
      open: false,
    },
    {
      n: 4,
      name: 'Limits',
      description: 'Does one box hold it? How many nodes? What binds?',
      average: null,
      answers: 0,
      open: false,
    },
    {
      n: 5,
      name: 'Scenarios',
      description: 'Interview prompts: chain it all into a capacity sketch',
      average: null,
      answers: 0,
      open: false,
    },
  ],
  weakest: [],
  concepts: [],
};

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

/** A one-component capacity sketch. */
export const SAMPLE_SKETCH: CapacitySketch = {
  type: 'sketch',
  components: [
    { name: 'Database', count: '1 primary + replicas', reason: '3.47k/s writes is light', icon: 'database' },
  ],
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
      pending: false,
    },
  ],
  sketch: SAMPLE_SKETCH,
};

/** The round the visual test resumes: the first step answered, the latency step up next. */
export const SAMPLE_VISUAL_ROUND: NapkinRound = {
  ...SAMPLE_ROUND,
  steps: [
    { question: SAMPLE_QUESTION, reveal: SAMPLE_ANSWER.reveal },
    { question: SAMPLE_PATH_QUESTION, reveal: null },
  ],
};

/** The URL shortener's design step, with the capacity sketch above its prompt. */
export const SAMPLE_DESIGN_QUESTION: NapkinQuestion = {
  index: 1,
  skill: 'design',
  skillName: 'Design question',
  tier: 5,
  kind: 'design',
  answerKind: 'Written · design',
  icon: 'pen',
  prompt:
    'Non-functional requirements: redirects p99 under **50 ms** for users worldwide, **99.99%** availability, short codes never collide. Which direction do you scale, and why? What tells you whether to scale reads or writes, and where is the contention?',
  hint: '',
  unit: null,
  options: [],
  path: null,
  design: {
    chip: 'Non-functional requirements',
    sketch: {
      type: 'sketch',
      components: [
        { name: 'App tier', count: '63 servers', reason: 'CPU-bound', icon: 'server' },
        { name: 'Cache', count: '7 nodes', reason: 'ops/s, not memory', icon: 'cache' },
        { name: 'Database', count: '1 primary + replicas', reason: '6.94k/s writes is light', icon: 'database' },
        { name: 'Queue', count: 'none', reason: 'nothing to buffer', icon: 'queue' },
      ],
    },
  },
};

/** The design step answered: a self-check with two key points and one red flag ticked, not saved yet. */
export const SAMPLE_DESIGN_REVEAL: NapkinReveal = {
  index: 1,
  skipped: false,
  score: null,
  points: 0,
  openBook: false,
  verdict: null,
  number: null,
  choice: null,
  design: {
    status: 'self',
    text: 'Reads dominate at 100:1, so I scale the read path: a cache in each region and read replicas. Writes peak near 7k/s, which one primary takes, but I would still put a queue in front of them.',
    points: [
      {
        id: 'read_path',
        text: 'Read-heavy (100:1): scale the read path with cache and read replicas',
        concept: 'read_scaling',
        weight: 25,
      },
      {
        id: 'one_primary',
        text: 'Writes (~6.94k/s peak) fit one primary: no write sharding, no queue',
        concept: 'write_scaling',
        weight: 20,
      },
      {
        id: 'regional_caches',
        text: '50 ms worldwide is under one cross-region round trip: serve redirects from regional or edge caches',
        concept: 'latency',
        weight: 20,
      },
      {
        id: 'id_blocks',
        text: 'One global counter is contended: hand each server a block of IDs (ranges), or hash with a collision check',
        concept: 'contention',
        weight: 15,
      },
      {
        id: 'hot_keys',
        text: 'Viral links are hot keys: replicate them across cache nodes or cache in-process',
        concept: 'contention',
        weight: 10,
      },
      {
        id: 'signals',
        text: 'Signals: cache ops/s per node vs 100k, DB reads vs 50k, replica lag, p99 latency',
        concept: 'signals',
        weight: 10,
      },
    ],
    flags: [
      { id: 'shards_writes', text: 'Shards the database for writes' },
      { id: 'write_queue', text: 'Puts a queue in front of the writes' },
      {
        id: 'cache_for_latency',
        text: 'Adds the cache to cut indexed-read latency instead of for volume and geography',
      },
      { id: 'one_region', text: 'Serves the whole world from one region' },
    ],
    model:
      "This is read-heavy at 100:1, so the read path is where scale goes. Peak creations are about 6.94k/s, well under what one Postgres primary handles, so writes stay on one primary with replicas for failover; no sharding, no queue. Redirects hit a cache first (7 nodes, sized by ops/s, not memory) and only ~5% reach the DB. A 50 ms p99 worldwide is less than one cross-region round trip, so I'd put read caches in each region or at the edge and replicate links out asynchronously; a new link taking a second to appear elsewhere is fine. For collisions, one shared counter becomes a contention point, so each app server leases a block of IDs and encodes them in base62 (7 characters). Viral links become hot keys, so I'd replicate those or cache them in-process. I'd scale when cache nodes approach 100k ops/s, DB reads approach 50k/s, replica lag grows, or p99 drifts toward the budget.",
    followUp: 'An app server crashes halfway through its ID block. What happens, and does it matter?',
    ticks: { points: ['read_path', 'regional_caches'], flags: ['write_queue'] },
    saved: false,
    selfScore: null,
    reason: 'off',
    hold: null,
    holdReason: null,
    grade: null,
    error: null,
  },
  solution: [],
  know: [],
  visuals: [],
};

/** A design reveal of one status. */
type DesignOf<S extends NapkinDesignReveal['status']> = Extract<NapkinDesignReveal, { status: S }>;

function selfCheckOf(reveal: NapkinReveal): DesignOf<'self'> {
  if (reveal.design?.status !== 'self') throw new Error('the sample design reveal is not a self-check');
  return reveal.design;
}

const SELF_CHECK = selfCheckOf(SAMPLE_DESIGN_REVEAL);
const DESIGN_COMMON = {
  text: SELF_CHECK.text,
  points: SELF_CHECK.points,
  flags: SELF_CHECK.flags,
  saved: false,
  selfScore: null,
  reason: null,
  grade: null,
  error: null,
} as const;

/** The same answer while Claude grades it: two key points ticked meanwhile, the model answer hidden. */
export const SAMPLE_PENDING_DESIGN: DesignOf<'pending'> = {
  ...DESIGN_COMMON,
  status: 'pending',
  ticks: { points: ['read_path', 'regional_caches'], flags: [] },
  model: null,
  followUp: null,
  hold: null,
  holdReason: null,
};

/** Claude's grade of the same answer: read path hit, one primary partial, the queue a red flag. */
export const SAMPLE_GRADE: NapkinGrade = {
  model: 'claude-sonnet-5',
  points: [
    {
      id: 'read_path',
      concept: 'read_scaling',
      mark: 'hit',
      quote: 'I scale the read path: a cache in each region and read replicas',
    },
    {
      id: 'one_primary',
      concept: 'write_scaling',
      mark: 'partial',
      quote: 'Writes peak near 7k/s, which one primary takes',
    },
    { id: 'regional_caches', concept: 'latency', mark: 'partial', quote: 'a cache in each region' },
    { id: 'id_blocks', concept: 'contention', mark: 'miss', quote: '' },
    { id: 'hot_keys', concept: 'contention', mark: 'miss', quote: '' },
    { id: 'signals', concept: 'signals', mark: 'miss', quote: '' },
  ],
  flags: [{ id: 'write_queue', quote: 'I would still put a queue in front of them' }],
  numbers: [
    { quote: '100:1', label: 'Read : write', value: '100:1', mark: 'ok' },
    { quote: '7k/s', label: 'Peak writes', value: '6.94k/s', mark: 'ok' },
  ],
  strengths: [
    'Leads with the read-to-write ratio and scales the read path because of it.',
    'Puts a cache in each region, which is the right shape for a worldwide latency target.',
  ],
  gaps: [
    'Say that ~7k writes/s fits one primary, so the writes need no queue.',
    'Say how short codes avoid contention: lease each server a block of IDs.',
  ],
};

/** The graded design step: score 35 (25 + 10 + 10 − 10 for the queue), at the tier 5 multiplier. */
export const SAMPLE_GRADED_REVEAL: NapkinReveal = {
  ...SAMPLE_DESIGN_REVEAL,
  score: 35,
  points: 11,
  design: {
    ...DESIGN_COMMON,
    status: 'graded',
    ticks: { points: ['read_path', 'regional_caches', 'id_blocks'], flags: [] },
    model: SELF_CHECK.model,
    followUp: SELF_CHECK.followUp,
    hold: null,
    holdReason: null,
    grade: SAMPLE_GRADE,
  },
};

/** The design step after grading gave up. */
export const SAMPLE_FAILED_DESIGN: DesignOf<'failed'> = {
  ...DESIGN_COMMON,
  status: 'failed',
  ticks: { points: [], flags: [] },
  model: SELF_CHECK.model,
  followUp: SELF_CHECK.followUp,
  hold: null,
  holdReason: null,
  error: 'Anthropic API returned 529 overloaded_error',
};

/** The round the design visual test resumes: the first step answered, then the design step's self-check. */
export const SAMPLE_DESIGN_ROUND: NapkinRound = {
  ...SAMPLE_ROUND,
  stepCount: 2,
  steps: [
    { question: SAMPLE_QUESTION, reveal: SAMPLE_ANSWER.reveal },
    { question: SAMPLE_DESIGN_QUESTION, reveal: SAMPLE_DESIGN_REVEAL },
  ],
};

/** A choice step, answered wrong with the numbers sheet open. */
export const SAMPLE_CHOICE_STEP: NapkinStep = {
  question: {
    ...SAMPLE_QUESTION,
    index: 1,
    skill: 'db_writes',
    skillName: 'DB write limits',
    kind: 'choice',
    answerKind: 'Decision',
    icon: 'database',
    prompt: 'Do link creations (3.47k/s peak) need anything beyond one DB primary?',
    hint: '',
    unit: null,
    options: ['Yes: shard by short code.', 'Yes: put a queue in front.', 'No: one primary takes it.'],
  },
  reveal: {
    index: 1,
    skipped: false,
    score: 0,
    points: 0,
    openBook: true,
    verdict: { text: 'Not quite', bad: true },
    number: null,
    choice: {
      options: [
        {
          label: 'Yes: shard by short code.',
          correct: false,
          note: 'Premature sharding: writes are well under one primary.',
        },
        { label: 'Yes: put a queue in front.', correct: false, note: 'Over-engineering: nothing to buffer.' },
        { label: 'No: one primary takes it.', correct: true, note: 'Right: under 10–20k simple writes/s.' },
      ],
      picked: 0,
    },
    design: null,
    solution: ['3.47k/s vs 10–20k/s per primary', 'one primary + replicas'],
    know: ['DB primary: 10–20k simple writes/s'],
    visuals: [{ type: 'meter', value: 3472.2, warn: 10000, max: 20000, unit: 'rate', label: 'writes vs one primary' }],
  },
};

/** The design step, written and self-checked: two of three key points ticked, saved at 70. */
export const SAMPLE_DESIGN_STEP: NapkinStep = {
  question: {
    ...SAMPLE_QUESTION,
    index: 2,
    skill: 'design',
    skillName: 'Design question',
    kind: 'design',
    answerKind: 'Written · design',
    icon: 'pen',
    prompt:
      'Non-functional requirements: redirects p99 under **50 ms** for users worldwide, **99.99%** availability. Which direction do you scale, and why?',
    hint: '',
    unit: null,
    design: { chip: 'Non-functional requirements', sketch: SAMPLE_SKETCH },
  },
  reveal: {
    index: 2,
    skipped: false,
    score: 70,
    points: 0,
    openBook: false,
    verdict: null,
    number: null,
    choice: null,
    design: {
      status: 'self',
      text: 'Reads dominate at 100:1, so cache redirects in each region. Writes fit one primary.',
      points: [
        { id: 'read_path', text: 'Read-heavy: scale the read path', concept: 'read_scaling', weight: 40 },
        { id: 'one_primary', text: 'Writes fit one primary', concept: 'write_scaling', weight: 30 },
        { id: 'hot_keys', text: 'Viral links are hot keys: replicate them', concept: 'contention', weight: 30 },
      ],
      flags: [{ id: 'shards_writes', text: 'Shards the database for writes' }],
      model: 'This is read-heavy at 100:1, so the read path is where scale goes. Writes stay on one primary.',
      followUp: 'An app server crashes halfway through its ID block. What happens?',
      ticks: { points: ['read_path', 'one_primary'], flags: [] },
      saved: true,
      selfScore: 70,
      reason: 'off',
      hold: null,
      holdReason: null,
      grade: null,
      error: null,
    },
    solution: [],
    know: [],
    visuals: [],
  },
};

/** A finished three-step scenario: what /napkin/history replays in its tests and screenshots. */
export const SAMPLE_REPLAY_ROUND: NapkinRound = {
  ...SAMPLE_ROUND,
  stepCount: 3,
  finishedAt: '2026-11-17T22:41:10Z',
  steps: [{ question: SAMPLE_QUESTION, reveal: SAMPLE_ANSWER.reveal }, SAMPLE_CHOICE_STEP, SAMPLE_DESIGN_STEP],
  summary: {
    score: 43,
    xp: 26,
    selfCheck: 70,
    openBook: true,
    rows: [
      ...SAMPLE_SUMMARY.rows,
      {
        index: 1,
        skill: 'db_writes',
        skillName: 'DB write limits',
        score: 0,
        points: 0,
        openBook: true,
        skipped: false,
        selfCheck: false,
        pending: false,
      },
      {
        index: 2,
        skill: 'design',
        skillName: 'Design question',
        score: 70,
        points: 0,
        openBook: false,
        skipped: false,
        selfCheck: true,
        pending: false,
      },
    ],
    sketch: SAMPLE_SKETCH,
  },
};

/** A page of history: the replay round, a drill, a preview and an older mixed drill. */
export const SAMPLE_HISTORY: NapkinHistory = {
  rounds: [
    {
      id: SAMPLE_REPLAY_ROUND.id,
      kind: 'scenario',
      template: 'shortener',
      title: 'Scenario · URL shortener',
      startedAt: '2026-11-17T22:25:29Z',
      finishedAt: '2026-11-17T22:41:10Z',
      stepCount: 3,
      score: 43,
      xp: 26,
      selfCheck: 70,
      openBook: true,
    },
    {
      id: 18,
      kind: 'drill',
      template: 'tier:2',
      title: 'Drill · Tier 2 Rates',
      startedAt: '2026-11-17T14:02:00Z',
      finishedAt: '2026-11-17T14:09:45Z',
      stepCount: 8,
      score: 88,
      xp: 212,
      selfCheck: null,
      openBook: false,
    },
    {
      id: 17,
      kind: 'scenario',
      template: 'chat',
      title: 'Scenario · Chat app',
      startedAt: '2026-11-16T19:30:00Z',
      finishedAt: '2026-11-16T19:33:12Z',
      stepCount: 9,
      score: null,
      xp: 0,
      selfCheck: null,
      openBook: false,
    },
    {
      id: 15,
      kind: 'drill',
      template: 'mixed',
      title: 'Mixed drill',
      startedAt: '2026-11-15T08:10:00Z',
      finishedAt: '2026-11-15T08:18:30Z',
      stepCount: 8,
      score: 71,
      xp: 160,
      selfCheck: null,
      openBook: false,
    },
  ],
  nextOffset: null,
};

/** The same round with the design step graded by Claude, for the AI reveal's visual test. */
export const SAMPLE_GRADED_ROUND: NapkinRound = {
  ...SAMPLE_DESIGN_ROUND,
  steps: [
    { question: SAMPLE_QUESTION, reveal: SAMPLE_ANSWER.reveal },
    { question: SAMPLE_DESIGN_QUESTION, reveal: SAMPLE_GRADED_REVEAL },
  ],
};
