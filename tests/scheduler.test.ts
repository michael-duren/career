import assert from 'node:assert/strict';
import test from 'node:test';
import {
  addDays,
  mondayOf,
  snapMinutes,
  zonedDate,
  localInstant,
  localFields,
  clockLabel,
  displayClock,
  draftMutation,
  earlierUnchecked,
  todaysTodos,
  weekSchema,
  withEndAfterStart,
  withSchedulingDate,
} from '../src/lib/scheduler.ts';
import { proposePlacement } from '../src/lib/scheduler-placement.ts';
import { defined } from './defined.ts';

void test('Monday weeks cross month/year and leap-day boundaries without browser timezone', () => {
  assert.equal(mondayOf('2027-01-03'), '2026-12-28');
  assert.equal(mondayOf('2028-03-01'), '2028-02-28');
  assert.equal(addDays('2028-02-28', 2), '2028-03-01');
});
void test('drag positions snap to quarter hours while labels preserve manual minute precision', () => {
  assert.equal(snapMinutes(68), 75);
  assert.equal(snapMinutes(66), 60);
  assert.equal(clockLabel(1505), '01:05 +1d');
});
void test('displayClock shows 12-hour times with no leading zero on the hour', () => {
  assert.equal(displayClock(0), '12:00 AM');
  assert.equal(displayClock(9 * 60), '9:00 AM');
  assert.equal(displayClock(12 * 60), '12:00 PM');
  assert.equal(displayClock(13 * 60 + 5), '1:05 PM');
  assert.equal(displayClock(23 * 60 + 59), '11:59 PM');
  assert.equal(displayClock(1505), '1:05 AM +1d');
});
void test('calendar today follows saved scheduler timezone', () => {
  assert.equal(zonedDate(new Date('2026-09-28T02:00:00Z'), 'America/Chicago'), '2026-09-27');
});
void test('local editor resolves repeated time early and rejects spring gaps', () => {
  assert.equal(localInstant('2026-11-01', '01:30', 'America/Chicago'), '2026-11-01T06:30:00.000Z');
  assert.throws(() => localInstant('2026-03-08', '02:30', 'America/Chicago'), /does not exist/);
  assert.equal(localInstant('2026-09-28', '05:17', 'Asia/Kolkata'), '2026-09-27T23:47:00.000Z');
  assert.deepEqual(localFields('2026-09-27T23:47:00Z', 'Asia/Kolkata'), {
    date: '2026-09-28',
    time: '05:17',
    offset: 'GMT+5:30',
  });
});

void test('response parsing normalizes server null collections and rejects malformed revisions', async () => {
  const { weekSchema } = await import('../src/lib/scheduler.ts');
  const value = {
    revision: 'r1',
    week: '2026-09-28',
    settings: {
      timeZone: 'UTC',
      defaultDay: { start: '05:00', end: '20:30', nextDay: false },
      weekdays: null,
      dates: null,
    },
    days: [],
    goals: null,
    sessions: null,
    rules: null,
    busy: null,
    warnings: null,
    remainingCapacityHours: 0,
  };
  assert.deepEqual(weekSchema.parse(value).sessions, []);
  assert.equal(weekSchema.safeParse({ ...value, revision: 5 }).success, false);
});
void test('editor requests preserve revision, minute precision, actual replacement and recurrence scope', async () => {
  const { weekSchema, draftMutation } = await import('../src/lib/scheduler.ts');
  const week = weekSchema.parse({
    revision: 'r1',
    week: '2026-09-28',
    settings: {
      timeZone: 'America/Chicago',
      defaultDay: { start: '05:00', end: '20:30', nextDay: false },
      weekdays: {},
      dates: {},
    },
    days: [],
    goals: [],
    sessions: [],
    rules: [],
    busy: [],
    warnings: [],
    remainingCapacityHours: 0,
  });
  const draft = {
    id: 'session',
    ruleId: 'rule',
    assignment: { goalId: 'goal', title: 'Learn' },
    date: '2026-09-28',
    start: '09:07',
    endDate: '2026-09-28',
    end: '10:22',
    mode: 'plan' as const,
    repeat: false,
    scope: 'date' as const,
  };
  const request = draftMutation(draft, week);
  assert.equal(request.revision, 'r1');
  assert.equal(request.action, 'session');
  assert.equal(request.session.plan?.start, '2026-09-28T14:07:00.000Z');
  assert.equal(request.session.exception, true);
  const rule = draftMutation({ ...draft, scope: 'future' }, week);
  assert.equal(rule.action, 'rule');
  assert.equal(rule.rule.durationMinutes, 75);
  const actual = draftMutation({ ...draft, mode: 'actual' }, week);
  assert.equal(actual.action, 'actual');
  assert.equal(actual.id, 'session');
  assert.equal(actual.actual.status, 'explicit');
});

void test('unchanged editor times retain the original instants across a repeated hour', async () => {
  const { weekSchema, draftMutation } = await import('../src/lib/scheduler.ts');
  const week = weekSchema.parse({
    revision: 'r1',
    week: '2026-10-26',
    settings: {
      timeZone: 'America/Chicago',
      defaultDay: { start: '00:00', end: '00:00', nextDay: true },
      weekdays: {},
      dates: {},
    },
    days: [],
    goals: [],
    sessions: [],
    rules: [],
    busy: [],
    warnings: [],
    remainingCapacityHours: 0,
  });
  const mutation = draftMutation(
    {
      id: 'historical',
      assignment: { goalId: 'goal', title: 'Learn' },
      date: '2026-11-01',
      start: '01:30',
      endDate: '2026-11-01',
      end: '01:30',
      originalStart: '2026-11-01T06:30:00Z',
      originalEnd: '2026-11-01T07:30:00Z',
      mode: 'actual',
      repeat: false,
      scope: 'date',
    },
    week,
  );
  assert.equal(mutation.action, 'actual');
  assert.equal((Date.parse(mutation.actual.end) - Date.parse(mutation.actual.start)) / 3600000, 1);
});

const placementWeek = (day: string, zone = 'America/Chicago', start = '09:00', end = '17:00', nextDay = false) => {
  const dayStart = localInstant(day, start, zone);
  const dayEnd = localInstant(nextDay ? addDays(day, 1) : day, end, zone);
  return weekSchema.parse({
    revision: 'r1',
    week: mondayOf(day),
    settings: { timeZone: zone, defaultDay: { start, end, nextDay }, weekdays: {}, dates: {} },
    days: [{ valid: true, date: day, interval: { start, end, nextDay }, start: dayStart, end: dayEnd }],
    goals: [
      {
        goal: {
          id: 'goal',
          title: 'Learn',
          color: '#123456',
          startDate: '2026-01-01',
          endDate: '2027-01-01',
          status: 'active',
          dailyHours: 1,
          selectedWeekdays: null,
          steps: [],
          dependsOn: [],
        },
        requiredHours: 1,
        actualHours: 0,
        remainingScheduledHours: 0,
        uncoveredHours: 0,
        excessHours: 0,
        unscheduledStepIds: [],
      },
    ],
    sessions: [],
    rules: [],
    busy: [],
    warnings: [],
    remainingCapacityHours: 8,
  });
};

void test('moving a block subtracts the 30-minute grab offset before snapping', () => {
  const week = placementWeek('2026-10-05');
  const session = defined(
    weekSchema.parse({
      ...week,
      sessions: [
        {
          id: 's',
          date: '2026-10-05',
          assignment: { goalId: 'goal', title: 'Learn' },
          plan: { start: '2026-10-05T14:00:00Z', end: '2026-10-05T15:00:00Z' },
          actual: null,
          state: 'accepted',
          exception: false,
          conflictIds: [],
        },
      ],
    }).sessions[0],
  );
  const result = proposePlacement(
    { kind: 'move', session, targetDate: '2026-10-05', startMinute: 570 },
    week,
    new Date('2026-10-01T00:00:00Z'),
  );
  assert.equal(result.kind, 'valid');
  assert.deepEqual(
    [result.start, result.end, result.draft.start, result.draft.end],
    ['2026-10-05T14:30:00.000Z', '2026-10-05T15:30:00.000Z', '09:30', '10:30'],
  );
});

void test('move and resize retain both computed fold instants and elapsed duration', () => {
  const week = placementWeek('2026-11-01', 'America/Chicago', '00:00', '04:00');
  const session = defined(
    weekSchema.parse({
      ...week,
      sessions: [
        {
          id: 's',
          date: '2026-11-01',
          assignment: { goalId: 'goal', title: 'Learn' },
          plan: { start: '2026-11-01T06:30:00Z', end: '2026-11-01T07:30:00Z' },
          actual: null,
          state: 'accepted',
          exception: false,
          conflictIds: [],
        },
      ],
    }).sessions[0],
  );
  const now = new Date('2026-10-01T00:00:00Z');
  const moved = proposePlacement({ kind: 'move', session, targetDate: '2026-11-01', startMinute: 90 }, week, now);
  assert.equal(moved.kind, 'valid');
  assert.deepEqual(
    [moved.start, moved.end, moved.draft.originalStart, moved.draft.originalEnd],
    ['2026-11-01T06:30:00.000Z', '2026-11-01T07:30:00.000Z', '2026-11-01T06:30:00.000Z', '2026-11-01T07:30:00.000Z'],
  );
  const request = draftMutation(moved.draft, week);
  if (request.action === 'session') {
    assert.deepEqual(
      [request.session.plan?.start, request.session.plan?.end],
      ['2026-11-01T06:30:00.000Z', '2026-11-01T07:30:00.000Z'],
    );
    assert.equal(
      (Date.parse(defined(request.session.plan).end) - Date.parse(defined(request.session.plan).start)) / 60000,
      60,
    );
  }
  const resized = proposePlacement({ kind: 'resize', session, edge: 'start', deltaMinutes: 60 }, week, now);
  assert.equal(resized.kind, 'invalid');
  const secondFold = defined(
    weekSchema.parse({
      ...week,
      sessions: [{ ...session, plan: { start: '2026-11-01T07:30:00Z', end: '2026-11-01T08:30:00Z' } }],
    }).sessions[0],
  );
  const secondFoldMove = proposePlacement(
    { kind: 'move', session: secondFold, targetDate: '2026-11-01', startMinute: 105 },
    week,
    now,
  );
  assert.equal(secondFoldMove.kind, 'valid');
  assert.deepEqual(
    [secondFoldMove.start, secondFoldMove.end],
    ['2026-11-01T07:45:00.000Z', '2026-11-01T08:45:00.000Z'],
  );
  const secondFoldMutation = draftMutation(secondFoldMove.draft, week);
  if (secondFoldMutation.action === 'session')
    assert.deepEqual(
      [secondFoldMutation.session.plan?.start, secondFoldMutation.session.plan?.end],
      ['2026-11-01T07:45:00.000Z', '2026-11-01T08:45:00.000Z'],
    );
  const nextDay = defined(
    weekSchema.parse({
      ...week,
      sessions: [
        { ...secondFold, date: '2026-11-02', plan: { start: '2026-11-02T07:30:00Z', end: '2026-11-02T08:30:00Z' } },
      ],
    }).sessions[0],
  );
  const movedFromOrdinaryDay = proposePlacement(
    { kind: 'move', session: nextDay, targetDate: '2026-11-01', startMinute: 105 },
    week,
    now,
  );
  assert.equal(movedFromOrdinaryDay.kind, 'valid');
  assert.deepEqual(
    [movedFromOrdinaryDay.start, movedFromOrdinaryDay.end],
    ['2026-11-01T06:45:00.000Z', '2026-11-01T07:45:00.000Z'],
  );
  const ordinarySameDay = defined(
    weekSchema.parse({
      ...week,
      sessions: [{ ...secondFold, plan: { start: '2026-11-01T08:30:00Z', end: '2026-11-01T09:30:00Z' } }],
    }).sessions[0],
  );
  const movedFromOrdinaryHour = proposePlacement(
    { kind: 'move', session: ordinarySameDay, targetDate: '2026-11-01', startMinute: 105 },
    week,
    now,
  );
  assert.equal(movedFromOrdinaryHour.kind, 'valid');
  assert.deepEqual(
    [movedFromOrdinaryHour.start, movedFromOrdinaryHour.end],
    ['2026-11-01T06:45:00.000Z', '2026-11-01T07:45:00.000Z'],
  );
  const earlyFoldWithSeconds = defined(
    weekSchema.parse({
      ...week,
      sessions: [{ ...secondFold, plan: { start: '2026-11-01T06:30:45Z', end: '2026-11-01T07:30:45Z' } }],
    }).sessions[0],
  );
  const movedFromEarlyFold = proposePlacement(
    { kind: 'move', session: earlyFoldWithSeconds, targetDate: '2026-11-01', startMinute: 105 },
    week,
    now,
  );
  assert.equal(movedFromEarlyFold.kind, 'valid');
  assert.deepEqual(
    [movedFromEarlyFold.start, movedFromEarlyFold.end],
    ['2026-11-01T06:45:00.000Z', '2026-11-01T07:45:00.000Z'],
  );
  const endResize = proposePlacement(
    { kind: 'resize', session: secondFold, edge: 'end', deltaMinutes: -30 },
    week,
    now,
  );
  assert.equal(endResize.kind, 'valid');
  assert.deepEqual([endResize.start, endResize.end], ['2026-11-01T07:30:00.000Z', '2026-11-01T08:00:00.000Z']);
  const endResizeMutation = draftMutation(endResize.draft, week);
  if (endResizeMutation.action === 'session')
    assert.deepEqual(
      [endResizeMutation.session.plan?.start, endResizeMutation.session.plan?.end],
      ['2026-11-01T07:30:00.000Z', '2026-11-01T08:00:00.000Z'],
    );
});

void test('placement rejects nonexistent spring wall time', () => {
  const week = placementWeek('2026-03-08', 'America/Chicago', '00:00', '04:00');
  const result = proposePlacement(
    {
      kind: 'assignment',
      assignment: { goalId: 'goal', title: 'Learn' },
      targetDate: '2026-03-08',
      startMinute: 150,
      durationMinutes: 60,
    },
    week,
    new Date('2026-01-01T00:00:00Z'),
  );
  assert.equal(result.kind, 'invalid');
  assert.match(result.message, /does not exist/);
});

void test('spring resize follows elapsed minutes across the clock jump', () => {
  const week = placementWeek('2026-03-08', 'America/Chicago', '00:00', '04:00');
  const session = defined(
    weekSchema.parse({
      ...week,
      sessions: [
        {
          id: 's',
          date: '2026-03-08',
          assignment: { goalId: 'goal', title: 'Learn' },
          plan: { start: '2026-03-08T07:30:00Z', end: '2026-03-08T08:00:00Z' },
          actual: null,
          state: 'accepted',
          exception: false,
          conflictIds: [],
        },
      ],
    }).sessions[0],
  );
  const result = proposePlacement(
    { kind: 'resize', session, edge: 'end', deltaMinutes: 30 },
    week,
    new Date('2026-01-01T00:00:00Z'),
  );
  assert.equal(result.kind, 'valid');
  assert.deepEqual(
    [result.start, result.end, result.draft.start, result.draft.end],
    ['2026-03-08T07:30:00.000Z', '2026-03-08T08:30:00.000Z', '01:30', '03:30'],
  );
  const mutation = draftMutation(result.draft, week);
  if (mutation.action === 'session')
    assert.deepEqual(
      [mutation.session.plan?.start, mutation.session.plan?.end],
      ['2026-03-08T07:30:00.000Z', '2026-03-08T08:30:00.000Z'],
    );
});

void test('post-midnight actual proposal keeps the owning column date through submission', () => {
  const week = placementWeek('2026-09-27', 'America/Chicago', '09:00', '02:00', true);
  const session = defined(
    weekSchema.parse({
      ...week,
      sessions: [
        {
          id: 's',
          date: '2026-09-27',
          assignment: { goalId: 'goal', title: 'Learn' },
          plan: { start: '2026-09-27T14:00:00Z', end: '2026-09-27T15:00:00Z' },
          actual: {
            status: 'explicit',
            date: '2026-09-27',
            start: '2026-09-27T14:00:00Z',
            end: '2026-09-27T15:00:00Z',
          },
          state: 'accepted',
          exception: false,
          conflictIds: [],
        },
      ],
    }).sessions[0],
  );
  const result = proposePlacement(
    { kind: 'move', session, targetDate: '2026-09-27', startMinute: 1500 },
    week,
    new Date('2026-10-02T00:00:00Z'),
  );
  assert.equal(result.kind, 'valid');
  assert.deepEqual(
    [result.draft.date, result.draft.startDate, result.start, result.end],
    ['2026-09-27', '2026-09-28', '2026-09-28T06:00:00.000Z', '2026-09-28T07:00:00.000Z'],
  );
  const request = draftMutation(result.draft, week);
  if (request.action === 'actual')
    assert.deepEqual(
      [request.actual.date, request.actual.start, request.actual.end],
      ['2026-09-27', '2026-09-28T06:00:00.000Z', '2026-09-28T07:00:00.000Z'],
    );
});

void test('proposal marks overlap but rejects invalid plan geometry and future actual ends', () => {
  const base = placementWeek('2026-10-05');
  const week = weekSchema.parse({
    ...base,
    sessions: [
      {
        id: 'other',
        date: '2026-10-05',
        assignment: { title: 'Busy' },
        plan: { start: '2026-10-05T14:00:00Z', end: '2026-10-05T15:00:00Z' },
        actual: null,
        state: 'accepted',
        exception: false,
        conflictIds: [],
      },
    ],
  });
  const assignment = { goalId: 'goal', title: 'Learn' };
  const now = new Date('2026-10-01T00:00:00Z');
  const conflict = proposePlacement(
    { kind: 'assignment', assignment, targetDate: '2026-10-05', startMinute: 570, durationMinutes: 60 },
    week,
    now,
  );
  assert.equal(conflict.kind, 'valid');
  assert.deepEqual(conflict.conflictIds, ['other']);
  const outside = proposePlacement(
    { kind: 'assignment', assignment, targetDate: '2026-10-05', startMinute: 1005, durationMinutes: 60 },
    week,
    now,
  );
  assert.equal(outside.kind, 'invalid');
  const actual = proposePlacement(
    { kind: 'assignment', assignment, targetDate: '2026-10-01', startMinute: 570, durationMinutes: 60 },
    week,
    new Date('2026-10-01T15:00:00Z'),
  );
  assert.equal(actual.kind, 'invalid');
  assert.match(actual.message, /future/);
});

void test('moving a past planned session stays a plan edit unless it holds explicit recorded times', () => {
  const base = placementWeek('2026-10-05');
  const planned = {
    id: 'past',
    date: '2026-10-05',
    assignment: { goalId: 'goal', title: 'Learn' },
    plan: { start: '2026-10-05T14:00:00Z', end: '2026-10-05T15:00:00Z' },
    actual: null,
    state: 'accepted',
    exception: false,
    conflictIds: [],
  };
  const week = weekSchema.parse({ ...base, sessions: [planned] });
  const later = new Date('2026-10-07T00:00:00Z');
  const moved = proposePlacement(
    { kind: 'move', session: defined(week.sessions[0]), targetDate: '2026-10-05', startMinute: 570 },
    week,
    later,
  );
  assert.equal(moved.kind, 'valid');
  assert.equal(moved.draft.mode, 'plan');
  const recorded = weekSchema.parse({
    ...base,
    sessions: [
      {
        ...planned,
        actual: { status: 'explicit', date: '2026-10-05', start: '2026-10-05T14:00:00Z', end: '2026-10-05T15:00:00Z' },
      },
    ],
  });
  const asActual = proposePlacement(
    { kind: 'move', session: defined(recorded.sessions[0]), targetDate: '2026-10-05', startMinute: 570 },
    recorded,
    later,
  );
  assert.equal(asActual.kind, 'valid');
  assert.equal(asActual.draft.mode, 'actual');
});

void test('actual placement allows outside-hours work and reports actual overlap', () => {
  const base = placementWeek('2026-09-27');
  const week = weekSchema.parse({
    ...base,
    sessions: [
      {
        id: 'other',
        date: '2026-09-27',
        assignment: { goalId: 'goal', title: 'Learn' },
        plan: null,
        actual: { status: 'explicit', date: '2026-09-27', start: '2026-09-27T08:00:00Z', end: '2026-09-27T09:00:00Z' },
        state: 'accepted',
        exception: false,
        conflictIds: [],
      },
    ],
  });
  const result = proposePlacement(
    {
      kind: 'assignment',
      assignment: { goalId: 'goal', title: 'Learn' },
      targetDate: '2026-09-27',
      startMinute: 210,
      durationMinutes: 60,
    },
    week,
    new Date('2026-10-02T00:00:00Z'),
  );
  assert.equal(result.kind, 'valid');
  assert.deepEqual(
    [result.draft.mode, result.start, result.end, result.conflictIds],
    ['actual', '2026-09-27T08:30:00.000Z', '2026-09-27T09:30:00.000Z', ['other']],
  );
});

void test('planning rejects an ineligible goal date', () => {
  const base = placementWeek('2026-10-05');
  const goal = defined(base.goals[0]);
  const week = weekSchema.parse({
    ...base,
    goals: [{ ...goal, goal: { ...goal.goal, pauses: [{ from: '2026-10-05', to: '2026-10-05' }] } }],
  });
  const result = proposePlacement(
    {
      kind: 'assignment',
      assignment: { goalId: 'goal', title: 'Learn' },
      targetDate: '2026-10-05',
      startMinute: 570,
      durationMinutes: 60,
    },
    week,
    new Date('2026-10-01T00:00:00Z'),
  );
  assert.equal(result.kind, 'invalid');
  assert.match(result.message, /not eligible/);
});

void test('display geometry includes early and late actuals and elapsed fold duration', async () => {
  const { displayAxis, intervalGeometry } = await import('../src/lib/scheduler.ts');
  const week = placementWeek('2026-11-01');
  week.sessions.push({
    id: 'fold',
    date: '2026-11-01',
    state: 'accepted',
    assignment: { title: 'Fold' },
    plan: null,
    actual: { status: 'explicit', date: '2026-11-01', start: '2026-11-01T06:30:00Z', end: '2026-11-01T07:30:00Z' },
    conflictIds: [],
    exception: false,
  });
  week.sessions.push({
    ...defined(week.sessions[0]),
    id: 'late',
    actual: { status: 'explicit', date: '2026-11-01', start: '2026-11-02T04:00:00Z', end: '2026-11-02T05:00:00Z' },
  });
  assert.deepEqual(intervalGeometry(defined(defined(week.sessions[0]).actual), '2026-11-01', week.settings.timeZone), {
    top: 90,
    height: 60,
  });
  assert.deepEqual(displayAxis(week), { start: 90, end: 1380 });
});
void test('quick add uses the selected future day and available remaining duration', async () => {
  const { quickAddSlot } = await import('../src/lib/scheduler.ts');
  const week = placementWeek('2026-11-02');
  assert.deepEqual(quickAddSlot(week, '2026-11-02', new Date('2026-11-02T22:30:00Z'), 60), {
    start: '2026-11-02T22:31:00.000Z',
    end: '2026-11-02T23:00:00.000Z',
  });
  assert.match(
    defined(quickAddSlot(week, '2026-11-02', new Date('2026-11-03T00:00:00Z'), 60).reason),
    /No valid future slot/,
  );
});
void test('double-click gap fills from the quarter hour to the next block, day end, or one hour', async () => {
  const { gapAt } = await import('../src/lib/scheduler.ts');
  const week = placementWeek('2026-10-05');
  const at = (clock: string) => Number(clock.slice(0, 2)) * 60 + Number(clock.slice(3));
  const before = new Date('2026-10-01T00:00:00Z');
  assert.deepEqual(gapAt(week, '2026-10-05', at('10:07'), before), { start: at('10:00'), end: at('11:00') });
  assert.deepEqual(gapAt(week, '2026-10-05', at('16:40'), before), { start: at('16:30'), end: at('17:00') });
  assert.equal(gapAt(week, '2026-10-05', at('08:59'), before), null);
  assert.equal(gapAt(week, '2026-10-05', at('17:00'), before), null);
  assert.equal(gapAt(week, '2026-10-06', at('10:00'), before), null);
  assert.deepEqual(gapAt(week, '2026-10-05', at('10:07'), new Date('2026-10-07T00:00:00Z')), {
    start: at('10:00'),
    end: at('11:00'),
  });
  const offQuarter = placementWeek('2026-10-05', 'America/Chicago', '09:10', '17:00');
  assert.deepEqual(gapAt(offQuarter, '2026-10-05', at('09:12'), before), { start: at('09:10'), end: at('10:10') });
  offQuarter.busy.push({ id: 'empty', title: 'Empty', start: '2026-10-05T15:30:00Z', end: '2026-10-05T15:30:00Z' });
  assert.deepEqual(gapAt(offQuarter, '2026-10-05', at('10:07'), before), { start: at('10:00'), end: at('11:00') });
  const invalid = placementWeek('2026-10-05');
  defined(invalid.days[0]).valid = false;
  assert.equal(gapAt(invalid, '2026-10-05', at('10:07'), before), null);
  const session = {
    id: 's',
    date: '2026-10-05',
    state: 'accepted' as const,
    assignment: { title: 'Block' },
    plan: { start: '2026-10-05T15:30:00Z', end: '2026-10-05T16:00:00Z' },
    actual: null,
    conflictIds: [],
    exception: false,
  };
  week.sessions.push(session);
  assert.deepEqual(gapAt(week, '2026-10-05', at('10:07'), before), { start: at('10:00'), end: at('10:30') });
  assert.equal(gapAt(week, '2026-10-05', at('10:45'), before), null);
  assert.equal(gapAt(week, '2026-10-05', at('10:30'), before), null);
  assert.deepEqual(gapAt(week, '2026-10-05', at('11:00'), before), { start: at('11:00'), end: at('12:00') });
  week.sessions.push({ ...session, id: 'elsewhere', date: '2026-10-06', plan: null });
  assert.deepEqual(gapAt(week, '2026-10-05', at('09:30'), before), { start: at('09:30'), end: at('10:30') });
  week.sessions.pop();
  assert.deepEqual(gapAt(week, '2026-10-05', at('11:05'), before), { start: at('11:00'), end: at('12:00') });
  week.busy.push({ id: 'b', title: 'Busy', start: '2026-10-05T17:10:00Z', end: '2026-10-05T17:40:00Z' });
  assert.deepEqual(gapAt(week, '2026-10-05', at('11:50'), before), { start: at('11:45'), end: at('12:10') });
  assert.equal(gapAt(week, '2026-10-05', at('12:20'), before), null);
  assert.deepEqual(gapAt(week, '2026-10-05', at('12:41'), before), { start: at('12:40'), end: at('13:40') });
  week.sessions.push({
    ...session,
    id: 'gone',
    state: 'canceled' as const,
    plan: { start: '2026-10-05T19:00:00Z', end: '2026-10-05T20:00:00Z' },
  });
  assert.deepEqual(gapAt(week, '2026-10-05', at('13:50'), before), { start: at('13:45'), end: at('14:45') });
});
void test('double-click gap is cut at now so the draft can be saved as actual work or a plan', async () => {
  const { gapAt } = await import('../src/lib/scheduler.ts');
  const week = placementWeek('2026-10-05');
  const at = (clock: string) => Number(clock.slice(0, 2)) * 60 + Number(clock.slice(3));
  const now = new Date('2026-10-05T15:40:30Z');
  assert.deepEqual(gapAt(week, '2026-10-05', at('10:07'), now), { start: at('10:00'), end: at('10:40') });
  assert.deepEqual(gapAt(week, '2026-10-05', at('10:40'), now), { start: at('10:41'), end: at('11:41') });
  assert.deepEqual(gapAt(week, '2026-10-05', at('10:42'), now), { start: at('10:41'), end: at('11:41') });
  assert.deepEqual(gapAt(week, '2026-10-05', at('10:50'), now), { start: at('10:45'), end: at('11:45') });
  assert.deepEqual(gapAt(week, '2026-10-05', at('09:10'), now), { start: at('09:00'), end: at('10:00') });
  assert.deepEqual(gapAt(week, '2026-10-05', at('10:07'), new Date('2026-10-05T15:00:30Z')), {
    start: at('10:01'),
    end: at('11:01'),
  });
  assert.deepEqual(gapAt(week, '2026-10-05', at('10:07'), new Date('2026-10-04T15:40:30Z')), {
    start: at('10:00'),
    end: at('11:00'),
  });
  week.busy.push({ id: 'b', title: 'Busy', start: '2026-10-05T16:00:00Z', end: '2026-10-05T17:00:00Z' });
  assert.deepEqual(gapAt(week, '2026-10-05', at('10:42'), now), { start: at('10:41'), end: at('11:00') });
  assert.equal(gapAt(week, '2026-10-05', at('10:59') + 0.5, new Date('2026-10-05T15:59:30Z')), null);
});
void test('double-click gap is unavailable when daylight saving skips or repeats its wall times', async () => {
  const { gapAt } = await import('../src/lib/scheduler.ts');
  const week = placementWeek('2026-03-08', 'America/Chicago', '00:00', '06:00');
  const before = new Date('2026-03-01T00:00:00Z');
  assert.equal(gapAt(week, '2026-03-08', 150, before), null);
  assert.equal(gapAt(week, '2026-03-08', 80, before), null);
  assert.deepEqual(gapAt(week, '2026-03-08', 190, before), { start: 180, end: 240 });
  const across = placementWeek('2026-03-08', 'America/Chicago', '00:00', '06:00');
  across.busy.push({ id: 'b', title: 'Busy', start: '2026-03-08T07:00:00Z', end: '2026-03-08T09:10:00Z' });
  assert.equal(gapAt(across, '2026-03-08', 245, before), null);
  assert.deepEqual(gapAt(across, '2026-03-08', 252, before), { start: 250, end: 310 });
  const fall = placementWeek('2026-11-01', 'America/New_York', '00:00', '06:00');
  fall.sessions.push({
    id: 'std',
    date: '2026-11-01',
    state: 'accepted',
    assignment: { title: 'Second 1 AM' },
    plan: { start: '2026-11-01T06:00:00Z', end: '2026-11-01T06:30:00Z' },
    actual: null,
    conflictIds: [],
    exception: false,
  });
  assert.equal(gapAt(fall, '2026-11-01', 100, before), null);
  assert.deepEqual(gapAt(fall, '2026-11-01', 190, before), { start: 180, end: 240 });
  const fold = placementWeek('2026-11-01', 'America/New_York', '00:00', '06:00');
  fold.sessions.push({
    id: 'late',
    date: '2026-11-01',
    state: 'accepted',
    assignment: { title: 'Second 1:40' },
    plan: { start: '2026-11-01T06:40:00Z', end: '2026-11-01T07:00:00Z' },
    actual: null,
    conflictIds: [],
    exception: false,
  });
  const inSecondHour = new Date('2026-11-01T06:20:30Z');
  assert.equal(gapAt(fold, '2026-11-01', 90, inSecondHour), null);
  assert.deepEqual(gapAt(fold, '2026-11-01', 70, inSecondHour), { start: 60, end: 80 });
  const spanning = placementWeek('2026-11-01', 'America/New_York', '00:00', '06:00');
  spanning.busy.push({ id: 'b', title: 'Busy', start: '2026-11-01T04:30:00Z', end: '2026-11-01T06:30:00Z' });
  assert.deepEqual(gapAt(spanning, '2026-11-01', 130, before), { start: 120, end: 180 });
});
void test('double-click gap follows overnight days, active intervals, and sessions drawn without one', async () => {
  const { gapAt } = await import('../src/lib/scheduler.ts');
  const at = (clock: string) => Number(clock.slice(0, 2)) * 60 + Number(clock.slice(3));
  const before = new Date('2026-10-01T00:00:00Z');
  const night = placementWeek('2026-10-05', 'America/Chicago', '20:00', '02:00', true);
  assert.deepEqual(gapAt(night, '2026-10-05', at('23:50'), before), { start: at('23:45'), end: at('24:45') });
  assert.deepEqual(gapAt(night, '2026-10-05', at('25:55'), before), { start: at('25:45'), end: at('26:00') });
  const overnightNow = new Date('2026-10-06T05:40:30Z');
  assert.deepEqual(gapAt(night, '2026-10-05', at('24:07'), overnightNow), { start: at('24:00'), end: at('24:40') });
  assert.deepEqual(gapAt(night, '2026-10-05', at('24:50'), overnightNow), { start: at('24:45'), end: at('25:45') });
  const early = placementWeek('2026-10-05', 'America/Chicago', '00:00', '06:00');
  early.sessions.push({
    id: 'spill',
    date: '2026-10-04',
    state: 'accepted',
    assignment: { title: 'Spill' },
    plan: { start: '2026-10-05T04:00:00Z', end: '2026-10-05T06:30:00Z' },
    actual: null,
    conflictIds: [],
    exception: false,
  });
  assert.equal(gapAt(early, '2026-10-05', at('00:50'), before), null);
  assert.deepEqual(gapAt(early, '2026-10-05', at('01:40'), before), { start: at('01:30'), end: at('02:30') });
  const base = {
    date: '2026-10-05',
    state: 'accepted' as const,
    assignment: { title: 'Block' },
    actual: null,
    conflictIds: [],
    exception: false,
  };
  night.sessions.push({
    ...base,
    id: 'late',
    date: '2026-10-06',
    plan: { start: '2026-10-06T04:00:00Z', end: '2026-10-06T05:30:00Z' },
  });
  assert.deepEqual(gapAt(night, '2026-10-05', at('24:40'), before), { start: at('24:30'), end: at('25:30') });
  assert.equal(gapAt(night, '2026-10-05', at('24:20'), before), null);

  const week = placementWeek('2026-10-05');
  const moved = {
    ...base,
    id: 'moved',
    plan: { start: '2026-10-05T19:00:00Z', end: '2026-10-05T20:00:00Z' },
    actual: {
      status: 'explicit' as const,
      date: '2026-10-05',
      start: '2026-10-05T20:00:00Z',
      end: '2026-10-05T21:00:00Z',
    },
  };
  week.sessions.push(moved);
  assert.equal(gapAt(week, '2026-10-05', at('15:30'), before), null);
  assert.deepEqual(gapAt(week, '2026-10-05', at('14:30'), before), { start: at('14:30'), end: at('15:00') });
  week.sessions[0] = { ...moved, actual: { ...moved.actual, status: 'skipped' as const } };
  assert.equal(gapAt(week, '2026-10-05', at('14:30'), before), null);
  assert.deepEqual(gapAt(week, '2026-10-05', at('15:30'), before), { start: at('15:30'), end: at('16:30') });
  week.sessions.push({ ...base, id: 'unplaced', plan: null });
  assert.equal(gapAt(week, '2026-10-05', at('09:30'), before), null);
  assert.deepEqual(gapAt(week, '2026-10-05', at('10:07'), before), { start: at('10:00'), end: at('11:00') });
});
void test('double-click gap stays clear of blocks with second-level edges', async () => {
  const { gapAt } = await import('../src/lib/scheduler.ts');
  const week = placementWeek('2026-10-05');
  const before = new Date('2026-10-01T00:00:00Z');
  week.busy.push({ id: 'b', title: 'Busy', start: '2026-10-05T15:00:30Z', end: '2026-10-05T15:20:30Z' });
  assert.deepEqual(gapAt(week, '2026-10-05', 10 * 60 + 25, before), { start: 10 * 60 + 21, end: 11 * 60 + 21 });
  assert.deepEqual(gapAt(week, '2026-10-05', 9 * 60 + 50, before), { start: 9 * 60 + 45, end: 10 * 60 });
  const early = placementWeek('2026-10-05');
  early.busy.push({ id: 'b', title: 'Busy', start: '2026-10-05T15:00:00Z', end: '2026-10-05T15:20:20Z' });
  assert.deepEqual(gapAt(early, '2026-10-05', 10 * 60 + 25, before), { start: 10 * 60 + 21, end: 11 * 60 + 21 });
});
void test('a draft with a new subgoal title sends it trimmed and rejects a blank one', () => {
  const week = placementWeek('2026-10-05');
  const draft = {
    assignment: { goalId: 'goal', title: 'Learn' },
    date: '2026-10-05',
    start: '10:00',
    endDate: '2026-10-05',
    end: '11:00',
    mode: 'plan' as const,
    repeat: false,
    scope: 'date' as const,
  };
  assert.equal(draftMutation(draft, week).newStep, undefined);
  assert.deepEqual(draftMutation({ ...draft, newStepTitle: '  Write cover letter ' }, week).newStep, {
    title: 'Write cover letter',
  });
  assert.deepEqual(draftMutation({ ...draft, repeat: true, newStepTitle: 'Weekly' }, week).newStep, {
    title: 'Weekly',
  });
  assert.throws(() => draftMutation({ ...draft, newStepTitle: '   ' }, week), /Enter a subgoal title/);
  // Recording actual work on an existing session keeps its assignment and never sends a new subgoal.
  const recorded = draftMutation(
    { ...draft, id: 'planned', mode: 'actual', start: '08:00', end: '08:30', newStepTitle: '' },
    week,
  );
  assert.equal(recorded.action, 'actual');
  assert.equal(recorded.newStep, undefined);
  assert.deepEqual(
    draftMutation({ ...draft, mode: 'actual', start: '08:00', end: '08:30', newStepTitle: 'Unplanned' }, week).newStep,
    { title: 'Unplanned' },
  );
  // Rule occurrences: "This date" saves the occurrence, "This and future" saves the rule; both carry the new subgoal.
  const thisDate = draftMutation({ ...draft, id: 'occ', ruleId: 'rule', scope: 'date', newStepTitle: 'Once' }, week);
  assert.deepEqual([thisDate.action, thisDate.newStep], ['session', { title: 'Once' }]);
  const future = draftMutation({ ...draft, id: 'occ', ruleId: 'rule', scope: 'future', newStepTitle: 'Weekly' }, week);
  assert.deepEqual([future.action, future.newStep], ['rule', { title: 'Weekly' }]);
});

void test('copying a recurring item snapshots activity and duration without its identity or history', async () => {
  const { copySessionItem, pasteSessionItem } = await import('../src/lib/scheduler.ts');
  const week = weekSchema.parse({
    revision: 'r1',
    week: '2026-09-28',
    settings: {
      timeZone: 'UTC',
      defaultDay: { start: '05:00', end: '20:30', nextDay: false },
      weekdays: {},
      dates: {},
    },
    remainingCapacityHours: 0,
    days: [
      {
        date: '2026-10-01',
        interval: { start: '05:00', end: '20:30', nextDay: false },
        start: '2026-10-01T05:00:00Z',
        end: '2026-10-01T20:30:00Z',
        valid: true,
      },
    ],
    sessions: [],
    rules: [],
  });
  const source = {
    id: 'original',
    ruleId: 'weekly',
    date: '2026-09-28',
    assignment: { goalId: 'goal', stepId: 'step', title: 'Study', goalTitle: 'Learn', color: '#67e8f9' },
    plan: { start: '2026-09-28T09:00:00Z', end: '2026-09-28T10:15:00Z' },
    actual: null,
    state: 'accepted',
    conflictIds: [],
    exception: false,
    notes: 'chapter 3',
  };
  const copied = copySessionItem(source, week);
  assert.deepEqual(copied, { assignment: source.assignment, durationMinutes: 75, notes: 'chapter 3' });
  source.assignment.title = 'Changed';
  assert.equal(copied.assignment.title, 'Study');
  const draft = pasteSessionItem(copied, week, '2026-10-01', new Date('2026-09-28T00:00Z'));
  assert.equal(draft.start, '05:00');
  assert.equal(draft.end, '06:15');
  const mutation = draftMutation(draft, week);
  assert.equal(mutation.action, 'session');
  assert.equal(mutation.id, undefined);
  assert.equal(mutation.session.ruleId, undefined);
  assert.equal(mutation.session.actual, null);
  assert.equal(mutation.session.assignment.stepId, 'step');
  assert.equal(mutation.notes, 'chapter 3');
  draft.assignment.title = 'Independent';
  assert.equal(copied.assignment.title, 'Study');
  week.busy = [{ id: 'busy', title: 'Meeting', start: '2026-10-01T05:30:00Z', end: '2026-10-01T06:00:00Z' }];
  const crowded = pasteSessionItem(copied, week, '2026-10-01', new Date('2026-09-28T00:00Z'));
  assert.equal(crowded.end, '06:15', 'a short free gap must not truncate the copied duration');
  const unavailable = pasteSessionItem(copied, week, '2026-10-01', new Date('2026-10-02T00:00Z'));
  assert.equal(unavailable.start, '');
  assert.match(unavailable.explanation ?? '', /No valid future slot/);
});

void test('copy uses recorded duration, skipped plans, and unresolved recurrence duration', async () => {
  const { copySessionItem } = await import('../src/lib/scheduler.ts');
  const week = weekSchema.parse({
    revision: 'r1',
    week: '2026-09-28',
    settings: {
      timeZone: 'UTC',
      defaultDay: { start: '05:00', end: '20:30', nextDay: false },
      weekdays: {},
      dates: {},
    },
    remainingCapacityHours: 0,
    rules: [
      {
        id: 'rule',
        weekday: 1,
        localStart: '09:00',
        durationMinutes: 45,
        effectiveFrom: '2026-09-28',
        assignment: { title: 'Lunch' },
      },
    ],
  });
  const source = {
    id: 'original',
    ruleId: 'rule',
    date: '2026-09-28',
    assignment: { title: 'Lunch', color: '#818cf8' },
    plan: { start: '2026-09-28T09:00:00Z', end: '2026-09-28T10:00:00Z' },
    actual: {
      status: 'explicit' as const,
      date: '2026-09-28',
      start: '2026-09-28T09:00:00Z',
      end: '2026-09-28T09:20:00Z',
    },
    state: 'accepted',
    conflictIds: [],
    exception: false,
  };
  assert.equal(copySessionItem(source, week).durationMinutes, 20);
  assert.equal(
    copySessionItem({ ...source, actual: { ...source.actual, status: 'skipped' } }, week).durationMinutes,
    60,
  );
  assert.deepEqual(copySessionItem({ ...source, plan: null, actual: null }, week), {
    assignment: { title: 'Lunch', color: '#818cf8' },
    durationMinutes: 45,
  });
});

void test("today's todos are the day's planned goal sessions in start order, done or not", () => {
  const session = (id: string, date: string, start: string, extra: Record<string, unknown> = {}) => ({
    id,
    date,
    assignment: { goalId: 'g', title: id },
    plan: { start, end: start.replace(/T(\d\d)/, (_, h) => `T${String(Number(h) + 1).padStart(2, '0')}`) },
    actual: null,
    state: 'accepted',
    conflictIds: [],
    exception: false,
    ...extra,
  });
  const week = weekSchema.parse({
    revision: 'r',
    week: '2026-11-23',
    settings: {
      timeZone: 'UTC',
      defaultDay: { start: '06:00', end: '22:00', nextDay: false },
      weekdays: null,
      dates: null,
    },
    days: [],
    goals: [],
    rules: [],
    busy: [],
    warnings: [],
    warningTargets: [],
    remainingCapacityHours: 0,
    sessions: [
      session('late', '2026-11-24', '2026-11-24T15:00:00Z'),
      session('early', '2026-11-24', '2026-11-24T09:00:00Z', {
        actual: { status: 'assumed', date: '2026-11-24', start: '2026-11-24T09:00:00Z', end: '2026-11-24T10:00:00Z' },
      }),
      session('lunch', '2026-11-24', '2026-11-24T12:00:00Z', { assignment: { title: 'lunch' } }),
      session('canceled', '2026-11-24', '2026-11-24T13:00:00Z', { state: 'canceled' }),
      session('tomorrow', '2026-11-25', '2026-11-25T09:00:00Z'),
      {
        ...session('unplanned', '2026-11-24', '2026-11-24T08:00:00Z'),
        plan: null,
        actual: { status: 'explicit', date: '2026-11-24', start: '2026-11-24T08:00:00Z', end: '2026-11-24T09:00:00Z' },
      },
    ],
  });
  assert.deepEqual(
    todaysTodos(week, '2026-11-24').map(s => s.id),
    ['early', 'late'],
  );
  // From tomorrow's view, only today's unchecked goal plans count as missed, plus kept ids.
  assert.deepEqual(
    earlierUnchecked(week, '2026-11-25').map(s => s.id),
    ['late'],
  );
  assert.deepEqual(
    earlierUnchecked(week, '2026-11-25', new Set(['early'])).map(s => s.id),
    ['early', 'late'],
  );
});

void test('a start edit past the end moves the end to the start plus an hour or the next item start', () => {
  const day = '2026-10-05';
  const sessionAt = (id: string, start: string, end: string, extra: Record<string, unknown> = {}) => ({
    id,
    date: day,
    assignment: { goalId: 'goal', title: 'Learn' },
    plan: { start, end },
    actual: null,
    state: 'accepted',
    exception: false,
    conflictIds: [],
    ...extra,
  });
  const week = weekSchema.parse({
    ...placementWeek(day),
    sessions: [
      // Starts before the new start, so it never limits the end.
      sessionAt('earlier', '2026-10-05T14:00:00Z', '2026-10-05T16:00:00Z'),
      // The draft's own session and canceled sessions do not count.
      sessionAt('self', '2026-10-05T15:10:00Z', '2026-10-05T15:40:00Z'),
      sessionAt('canceled', '2026-10-05T15:15:00Z', '2026-10-05T15:45:00Z', { state: 'canceled' }),
      // Recorded work counts at its actual start, not its plan.
      sessionAt('recorded', '2026-10-05T15:05:00Z', '2026-10-05T16:00:00Z', {
        actual: { status: 'explicit', date: day, start: '2026-10-05T15:50:00Z', end: '2026-10-05T16:30:00Z' },
      }),
      // A skipped actual counts at its plan start, and an item starting exactly at the new start does not count.
      sessionAt('skipped', '2026-10-05T22:20:00Z', '2026-10-05T23:00:00Z', {
        actual: { status: 'skipped', date: day, start: '2026-10-05T21:10:00Z', end: '2026-10-05T21:20:00Z' },
      }),
      sessionAt('at-start', '2026-10-05T21:00:00Z', '2026-10-05T21:10:00Z'),
    ],
    busy: [{ id: 'b', title: 'Dentist', start: '2026-10-05T19:30:00Z', end: '2026-10-05T20:00:00Z' }],
  });
  const draft = {
    id: 'self',
    assignment: { goalId: 'goal', title: 'Learn' },
    date: day,
    startDate: day,
    start: '09:00',
    endDate: day,
    end: '10:00',
    mode: 'plan' as const,
    repeat: false,
    scope: 'date' as const,
  };
  const ends = (start: string, end = draft.end) => {
    const next = withEndAfterStart({ ...draft, start, end }, week);
    return [next.endDate, next.end];
  };
  assert.deepEqual(ends('12:00'), [day, '13:00'], 'nothing starts within the hour');
  assert.deepEqual(ends('10:30'), [day, '10:50'], 'the recorded session starts 20 minutes in');
  assert.deepEqual(ends('14:00'), [day, '14:30'], 'the busy block starts 30 minutes in');
  assert.deepEqual(ends('10:00'), [day, '10:50'], 'an end equal to the start is not after it');
  assert.deepEqual(ends('23:30'), ['2026-10-06', '00:30'], 'the end crosses midnight');
  assert.deepEqual(ends('16:00'), [day, '17:00'], 'the skipped actual and the item at the start do not limit');
  assert.deepEqual(ends('16:30'), [day, '17:20'], 'the skipped session counts at its plan start');
  assert.deepEqual(ends('12:00', ''), [day, '13:00'], 'a missing end is filled');
  const unchanged = { ...draft, start: '09:30' };
  assert.equal(withEndAfterStart(unchanged, week), unchanged, 'an end after the start stays');
  const blank = { ...draft, start: '' };
  assert.equal(withEndAfterStart(blank, week), blank, 'an invalid start leaves the end alone');
  const moved = withEndAfterStart({ ...draft, start: '12:00' }, week);
  assert.equal(moved.originalEnd, '2026-10-05T18:00:00.000Z');
  const mutation = draftMutation(moved, week);
  assert.equal(mutation.action, 'session');
  assert.deepEqual(mutation.session.plan, { start: '2026-10-05T17:00:00.000Z', end: '2026-10-05T18:00:00.000Z' });
});

void test('a new scheduling date keeps the end on the same day offset from the start', () => {
  const week = placementWeek('2026-10-05');
  const overnight = {
    assignment: { goalId: 'goal', title: 'Learn' },
    date: '2026-10-05',
    startDate: '2026-10-05',
    start: '22:00',
    endDate: '2026-10-06',
    end: '01:00',
    mode: 'plan' as const,
    repeat: false,
    scope: 'date' as const,
  };
  const moved = withEndAfterStart(withSchedulingDate(overnight, '2026-10-07'), week);
  assert.deepEqual(
    [moved.date, moved.startDate, moved.start, moved.endDate, moved.end],
    ['2026-10-07', '2026-10-07', '22:00', '2026-10-08', '01:00'],
  );
  assert.equal(withSchedulingDate(overnight, '').endDate, '');
});

void test('a mutation carries notes only when the draft changed them', async () => {
  const { notesChange } = await import('../src/lib/scheduler.ts');
  const draft = {
    assignment: { title: 'Lunch' },
    date: '2026-10-01',
    start: '12:00',
    endDate: '2026-10-01',
    end: '13:00',
    mode: 'plan' as const,
    repeat: false,
    scope: 'date' as const,
  };
  assert.deepEqual(notesChange(draft), {});
  assert.deepEqual(notesChange({ ...draft, notes: '' }), {});
  assert.deepEqual(notesChange({ ...draft, notes: 'same', originalNotes: 'same' }), {});
  assert.deepEqual(notesChange({ ...draft, notes: 'new' }), { notes: 'new' });
  assert.deepEqual(notesChange({ ...draft, notes: '', originalNotes: 'old' }), { notes: '' });
});
