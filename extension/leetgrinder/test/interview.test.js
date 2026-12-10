// Timer settings, interview mode and the reminder lists.
import test from 'node:test';
import assert from 'node:assert/strict';
import lib from '../lib.js';

const MIN = 60000;
const minutes = ms => ms.map(x => x / MIN);

test('cleanSettings and validSetting', () => {
  assert.deepEqual(lib.cleanSettings(undefined), { nudgeMinutes: 25, interviewMinutes: 35 });
  assert.deepEqual(lib.cleanSettings({ nudgeMinutes: 40, interviewMinutes: 45 }), {
    nudgeMinutes: 40,
    interviewMinutes: 45,
  });
  for (const bad of [4, 121, 30.5, '', null, 'x', {}])
    assert.equal(lib.cleanSettings({ nudgeMinutes: bad }).nudgeMinutes, 25);
  assert.equal(lib.validSetting('interviewMinutes', '45'), 45);
  assert.equal(lib.validSetting('interviewMinutes', 14), null);
  assert.equal(lib.validSetting('interviewMinutes', 91), null);
  assert.equal(lib.validSetting('unknown', 30), null);
});

test('shouldNudge and inferOutcome follow the nudge setting', () => {
  const timer = { startedAt: 0, activeMs: 30 * MIN, nudged: false };
  assert.ok(lib.shouldNudge(timer, 30 * MIN));
  assert.ok(!lib.shouldNudge(timer, 30 * MIN, 40));
  assert.ok(lib.shouldNudge({ ...timer, activeMs: 40 * MIN }, 40 * MIN, 40));
  // An interview run has its own phases.
  assert.ok(!lib.shouldNudge({ ...timer, interview: lib.startInterview({}, 35, 0).interview }, 30 * MIN));
  assert.equal(lib.inferOutcome(30, 40), 'solved');
  assert.equal(lib.inferOutcome(41, 40), 'struggled');
});

test('planPhases splits by weight in whole minutes', () => {
  const table = {
    20: [3, 4, 7, 4, 2],
    25: [3, 6, 9, 5, 2],
    30: [4, 7, 10, 6, 3],
    35: [5, 8, 12, 7, 3],
    45: [6, 10, 16, 9, 4],
    60: [8, 14, 21, 12, 5],
  };
  for (const [total, want] of Object.entries(table)) {
    const got = minutes(lib.planPhases(Number(total) * MIN));
    assert.deepEqual(got, want, `${total} min`);
    assert.equal(
      got.reduce((a, b) => a + b, 0),
      Number(total),
    );
  }
  // Below the floors' sum every phase still gets its floor.
  assert.deepEqual(minutes(lib.planPhases(10 * MIN)), [2, 3, 5, 3, 1]);
  // A re-plan splits what is left across the phases still to come.
  assert.deepEqual(minutes(lib.planPhases(30 * MIN, 1, 1000)), [8, 12, 7, 3]);
});

test('allocate keeps floors and re-splits the rest', () => {
  // The light item would get 1 of 10 by weight; its floor of 3 is kept.
  assert.deepEqual(
    lib.allocate(10, [
      { weight: 9, floor: 1 },
      { weight: 1, floor: 3 },
    ]),
    [7, 3],
  );
  assert.deepEqual(
    lib.allocate(3, [
      { weight: 1, floor: 2 },
      { weight: 1, floor: 2 },
    ]),
    [2, 2],
  );
});

test('an interview run moves through its phases and re-plans', () => {
  const t0 = 1_000_000;
  let timer = lib.startInterview({ startedAt: t0 }, 35, t0);
  let view = lib.interviewView(timer.interview, t0 + 2 * MIN);
  assert.equal(view.label, 'Understand');
  assert.equal(view.index, 0);
  assert.equal(view.budgetMs, 5 * MIN);
  assert.equal(view.leftMs, 3 * MIN);
  assert.deepEqual(
    view.segments.map(s => s.state),
    ['current', 'next', 'next', 'next', 'next'],
  );

  // Understand ran 3 minutes over: the 27 minutes left are re-split, so the
  // later phases shrink.
  timer = lib.nextPhase(timer, t0 + 8 * MIN);
  view = lib.interviewView(timer.interview, t0 + 8 * MIN);
  assert.equal(view.label, 'Approach');
  assert.equal(view.segments[0].ms, 8 * MIN);
  assert.equal(view.segments[0].state, 'done');
  // 27 min by weight 8:12:7:3 is 7:12, 10:48, 6:18 and 2:42.
  assert.deepEqual(
    view.segments.slice(1).map(s => s.ms / 1000),
    [432, 648, 378, 162],
  );

  // Over the phase budget, leftMs goes negative.
  view = lib.interviewView(timer.interview, t0 + 8 * MIN + view.budgetMs + 5000);
  assert.equal(view.leftMs, -5000);
  assert.equal(lib.formatLeft(view.leftMs), '0:05 over');
  assert.equal(lib.formatLeft(65000), '1:05 left');

  for (let i = 0; i < 3; i++) timer = lib.nextPhase(timer, t0 + (12 + i * 5) * MIN);
  assert.deepEqual(timer.interview.starts, [0, 8 * MIN, 12 * MIN, 17 * MIN, 22 * MIN]);
  view = lib.interviewView(timer.interview, t0 + 25 * MIN);
  assert.equal(view.label, 'Wrap up');
  // Finishing Trace early gives Wrap up all 13 minutes left.
  assert.equal(view.budgetMs, 13 * MIN);
  assert.ok(view.last && !view.finished);

  // Next on the last phase finishes the run, and its time stops.
  timer = lib.nextPhase(timer, t0 + 30 * MIN);
  view = lib.interviewView(timer.interview, t0 + 50 * MIN);
  assert.ok(view.finished);
  assert.equal(view.elapsedMs, 30 * MIN);
  assert.ok(view.segments.every(s => s.state === 'done'));
  assert.equal(lib.nextPhase(timer, t0 + 60 * MIN), timer);
});

test('pausing the timer holds the interview run', () => {
  const t0 = 0;
  let timer = lib.startInterview({ startedAt: t0, paused: false }, 30, t0);
  timer = lib.setPaused(timer, true, t0 + 5 * MIN);
  assert.equal(lib.interviewElapsed(timer.interview, t0 + 20 * MIN), 5 * MIN);
  timer = lib.setPaused(timer, false, t0 + 20 * MIN);
  assert.equal(lib.interviewElapsed(timer.interview, t0 + 22 * MIN), 7 * MIN);
  // A second pause or resume changes nothing.
  const twice = lib.setPaused(lib.setPaused(timer, true, t0 + 22 * MIN), true, t0 + 25 * MIN);
  assert.equal(lib.interviewElapsed(twice.interview, t0 + 30 * MIN), 7 * MIN);
  assert.deepEqual(lib.setPaused(timer, false, t0 + 23 * MIN).interview, timer.interview);
  // Next while paused starts the phase at the held time.
  assert.deepEqual(lib.nextPhase(twice, t0 + 30 * MIN).interview.starts, [0, 7 * MIN]);
  // A run started while paused waits for resume, then counts.
  let paused = lib.startInterview({ startedAt: t0, paused: true }, 30, t0);
  assert.equal(lib.interviewElapsed(paused.interview, t0 + 10 * MIN), 0);
  paused = lib.setPaused(paused, false, t0 + 10 * MIN);
  assert.equal(lib.interviewElapsed(paused.interview, t0 + 13 * MIN), 3 * MIN);
});

test('a running interview is kept by a second start and across expiry', () => {
  const t0 = 0;
  const timer = lib.startInterview({ startedAt: t0 }, 35, t0);
  assert.equal(lib.startInterview(timer, 45, t0 + MIN), timer);
  // The problem was closed for an hour: a fresh timer, the run carries on.
  const later = t0 + 60 * MIN;
  const fresh = lib.freshTimer(timer, later);
  assert.equal(fresh.startedAt, later);
  assert.equal(fresh.activeMs, 0);
  assert.equal(fresh.interview, timer.interview);
  assert.ok(!fresh.paused);
  assert.ok(!fresh.assisted);
  assert.ok(lib.freshTimer({ ...timer, assisted: true }, later).assisted);
  assert.equal(lib.interviewElapsed(fresh.interview, later), 60 * MIN);
  // A held run stays held, with the timer paused so play resumes it.
  const held = lib.setPaused(timer, true, t0 + MIN);
  assert.ok(lib.freshTimer(held, later).paused);
  // Past the timer's 12-hour age, or with no run, the timer starts clean.
  assert.ok(!lib.freshTimer(timer, t0 + 13 * 60 * MIN).interview);
  assert.ok(!lib.freshTimer(null, later).interview);
  // Restarting, manually or after a log, ends the run.
  assert.ok(!lib.restartTimer(timer, t0 + MIN, true).interview);
  assert.ok(!lib.restartTimer(timer, t0 + MIN).interview);
});

test('validTimerPatch', () => {
  for (const ok of [
    {},
    { paused: true },
    { interview: 'start', minutes: 35 },
    { interview: 'next' },
    { interview: 'end' },
  ])
    assert.ok(lib.validTimerPatch(ok), JSON.stringify(ok));
  for (const bad of [
    null,
    'x',
    { interview: 'start' },
    { interview: 'start', minutes: 14 },
    { interview: 'start', minutes: 91 },
    { interview: 'start', minutes: '35' },
    { interview: 'start', minutes: 30.5 },
    { interview: 'skip' },
  ])
    assert.ok(!lib.validTimerPatch(bad), JSON.stringify(bad));
});

test('prefillFrom uses the interview run', () => {
  const t0 = 0;
  const timer = { ...lib.startInterview({ startedAt: t0, activeMs: 2 * MIN }, 35, t0), assisted: false };
  assert.deepEqual(lib.prefillFrom(timer, t0 + 31 * MIN), {
    outcome: 'solved',
    minutes: 31,
    openMinutes: 31,
    assisted: false,
    interview: true,
    interviewMinutes: 35,
  });
  assert.equal(lib.prefillFrom(timer, t0 + 35 * MIN).outcome, 'solved');
  assert.equal(lib.prefillFrom(timer, t0 + 35 * MIN + 1000).outcome, 'struggled');
  // Active time does not apply: talking without input still counts.
  assert.equal(lib.prefillFrom(timer, t0 + 20 * MIN).minutes, 20);
});

test('buildAttempt carries the interview flag only when set', () => {
  const fields = {
    id: '3f2c1a4e-8b9d-4c6e-9f0a-1b2c3d4e5f60',
    problemSlug: 'two-sum',
    outcome: 'unfinished',
    minutes: 30,
    assisted: false,
    notes: '',
    isReview: false,
    timeComplexity: '',
    spaceComplexity: '',
  };
  assert.equal(lib.buildAttempt({ ...fields, interview: true }, null, false).interview, true);
  assert.ok(!('interview' in lib.buildAttempt(fields, null, false)));
  assert.equal(lib.attemptProblem({ ...lib.buildAttempt(fields, null, false), interview: 1 }), 'Invalid attempt.');
});

test('reminder lists', () => {
  assert.equal(lib.HOW_TO_SOLVE.length, 5);
  assert.match(lib.HOW_TO_SOLVE[0], /^What is the unknown\?/);
  assert.ok(lib.DEBUG_STEPS.some(step => /line by line/.test(step) && /in memory/.test(step)));
  assert.equal(lib.INTERVIEW_PHASES.length, 5);
});
