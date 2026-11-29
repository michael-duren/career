/**
 * Saved on new goals. The API requires a hex color on every goal, but nothing draws it any more:
 * goals are told apart by patterns (src/lib/ui.ts goalPattern). Same default as the MCP server.
 */
export const DEFAULT_GOAL_COLOR = '#67e8f9';

export interface Goal {
  id: string;
  status: 'planned' | 'active' | 'done' | 'dropped';
  dependsOn: string[];
  title: string;
  startDate: string;
  endDate: string;
  color: string;
  dailyHours?: number;
  selectedWeekdays?: number[];
  createdAt: string;
  updatedAt: string;
  notes: { id: string; body: string; createdAt: string }[];
  metadata: Record<string, string>;
  steps: { id: string; title: string; done: boolean }[];
}
/** A goal's prerequisites. Goals saved before dependencies existed have no dependsOn. */
export function goalDependsOn(goal: { dependsOn?: string[] | null | undefined }): string[] {
  return goal.dependsOn ?? [];
}
export const DAY = 86400000;
export const dayNumber = (date: string) => Date.parse(`${date}T00:00:00Z`) / DAY;
export const dayString = (day: number) => new Date(day * DAY).toISOString().slice(0, 10);
const allWeekdays = [1, 2, 3, 4, 5, 6, 7];
export function goalWeekdays(goal: Goal): number[] {
  const days = goal.selectedWeekdays ?? allWeekdays;
  if (days.some(day => !Number.isInteger(day) || day < 1 || day > 7) || new Set(days).size !== days.length) {
    throw new TypeError('selectedWeekdays must contain unique ISO weekdays from 1 through 7');
  }
  return days;
}
const isoWeekday = (day: number) => ((((day + 3) % 7) + 7) % 7) + 1;
function selectedDayCount(selected: number[], start: number, end: number): number {
  const length = Math.max(0, end - start);
  const fullWeeks = Math.floor(length / 7);
  let count = fullWeeks * selected.length;
  for (let offset = fullWeeks * 7; offset < length; offset++) {
    if (selected.includes(isoWeekday(start + offset))) count++;
  }
  return count;
}
export function shiftGoal(goal: Goal, days: number, mode: 'move' | 'start' | 'end'): Goal {
  const start = dayNumber(goal.startDate),
    end = dayNumber(goal.endDate);
  const lower = dayNumber('1900-01-01'),
    upper = dayNumber('2200-12-31');
  const delta = Math.max(lower - start, Math.min(upper - end, days));
  return {
    ...goal,
    startDate: dayString(
      mode === 'move' ? start + delta : mode === 'start' ? Math.max(lower, Math.min(end, start + days)) : start,
    ),
    endDate: dayString(
      mode === 'move' ? end + delta : mode === 'end' ? Math.min(upper, Math.max(start, end + days)) : end,
    ),
  };
}
export function monthOffset(date: string, months: number): string {
  const parsed = new Date(`${date}T00:00:00Z`);
  const day = parsed.getUTCDate();
  parsed.setUTCDate(1);
  parsed.setUTCMonth(parsed.getUTCMonth() + months);
  const last = new Date(Date.UTC(parsed.getUTCFullYear(), parsed.getUTCMonth() + 1, 0)).getUTCDate();
  parsed.setUTCDate(Math.min(day, last));
  return parsed.toISOString().slice(0, 10);
}

/** Inclusive date ranges; split only at goal boundaries, even for multi-year plans. */
export function workloadFor(goals: Goal[], draft: Goal) {
  const start = dayNumber(draft.startDate),
    end = dayNumber(draft.endDate) + 1;
  const others = goals.filter(g => g.id !== draft.id && dayNumber(g.startDate) < end && dayNumber(g.endDate) >= start);
  const all = [...others, draft];
  const policies = all.map(goal => ({
    goal,
    start: dayNumber(goal.startDate),
    end: dayNumber(goal.endDate) + 1,
    selected: goalWeekdays(goal),
  }));
  const boundaries = [
    ...new Set([start, end, ...policies.flatMap(policy => [Math.max(start, policy.start), Math.min(end, policy.end)])]),
  ].sort((a, b) => a - b);
  const segments: { start: number; end: number; weekdays: number[]; count: number; hours: number; unknown: number }[] =
    [];
  for (const [index, from] of boundaries.entries()) {
    const to = boundaries.at(index + 1);
    if (to === undefined) break;
    const active = policies.filter(policy => policy.start <= from && policy.end >= to);
    const patterns = new Map<string, { weekdays: number[]; count: number; hours: number; unknown: number }>();
    for (const weekday of allWeekdays) {
      const required = active.filter(policy => policy.selected.includes(weekday));
      const count = required.length;
      const hours = required.reduce((sum, policy) => sum + (policy.goal.dailyHours ?? 0), 0);
      const unknown = required.filter(policy => policy.goal.dailyHours === undefined).length;
      const key = `${String(count)}:${String(hours)}:${String(unknown)}`;
      const pattern = patterns.get(key);
      if (pattern) pattern.weekdays.push(weekday);
      else patterns.set(key, { weekdays: [weekday], count, hours, unknown });
    }
    for (const pattern of patterns.values()) {
      const previous = segments.at(-1);
      if (
        previous?.end === from &&
        previous.count === pattern.count &&
        previous.hours === pattern.hours &&
        previous.unknown === pattern.unknown &&
        previous.weekdays.join() === pattern.weekdays.join()
      )
        previous.end = to;
      else segments.push({ start: from, end: to, ...pattern });
    }
  }
  return {
    others,
    segments,
    peakHours: Math.max(0, ...segments.map(s => s.hours)),
    peakCount: Math.max(0, ...segments.map(s => s.count)),
  };
}

/** Average over every visible calendar day, including days with no goals. End is exclusive. */
export function timelineHours(goals: Goal[], start: number, end: number) {
  let total = 0,
    unknown = 0;
  for (const goal of goals) {
    const from = Math.max(start, dayNumber(goal.startDate)),
      to = Math.min(end, dayNumber(goal.endDate) + 1);
    const selected = goalWeekdays(goal);
    const applicable = selectedDayCount(selected, from, to);
    if (!applicable) continue;
    if (goal.dailyHours === undefined) unknown++;
    else total += applicable * goal.dailyHours;
  }
  return { total, average: end > start ? total / (end - start) : 0, unknown };
}

/**
 * What the timeline draws for a goal. Late = neither done nor dropped, the end date is before today,
 * and steps are still open (a goal whose steps are all done is not late; same rule as Home).
 */
export type GoalState = 'active' | 'planned' | 'done' | 'dropped' | 'late';
export function goalState(goal: Goal, today: string): GoalState {
  if (goal.status === 'done' || goal.status === 'dropped') return goal.status;
  const stepsDone = goal.steps.length > 0 && goal.steps.every(step => step.done);
  return goal.endDate < today && !stepsDone ? 'late' : goal.status;
}

/** Share of the span to hatch: all of a done goal, otherwise steps done / steps. */
export function goalProgress(goal: Goal): number {
  if (goal.status === 'done') return 1;
  return goal.steps.length ? goal.steps.filter(step => step.done).length / goal.steps.length : 0;
}

/** The tag drawn after a goal's span: late, done, dropped, steps done/total, or nothing. */
export function goalTag(goal: Goal, today: string): string {
  const state = goalState(goal, today);
  if (state === 'late' || state === 'done' || state === 'dropped') return state;
  return goal.steps.length ? `${String(goal.steps.filter(step => step.done).length)}/${String(goal.steps.length)}` : '';
}

/** Header counts. Late goals are also counted under their status (active or planned); dropped goals are not counted. */
export function timelineCounts(goals: Goal[], today: string) {
  const counts = { active: 0, planned: 0, done: 0, late: 0 };
  for (const goal of goals) {
    if (!(goal.status in counts)) continue;
    counts[goal.status as keyof typeof counts]++;
    if (goalState(goal, today) === 'late') counts.late++;
  }
  return counts;
}

/**
 * The months that cover every goal: from the first goal's start month through the last goal's end
 * month, at least `minimum` months long. With no goals it is `minimum` months from the first of `fallback`'s month.
 */
export function fitRange(goals: Goal[], fallback: string, minimum = 6): { anchor: string; months: number } {
  const firstGoal = goals.at(0);
  if (!firstGoal) return { anchor: fallback.slice(0, 7) + '-01', months: minimum };
  const first = goals.reduce((min, goal) => (goal.startDate < min ? goal.startDate : min), firstGoal.startDate);
  const last = goals.reduce((max, goal) => (goal.endDate > max ? goal.endDate : max), firstGoal.endDate);
  const months =
    (Number(last.slice(0, 4)) - Number(first.slice(0, 4))) * 12 +
    Number(last.slice(5, 7)) -
    Number(first.slice(5, 7)) +
    1;
  return { anchor: first.slice(0, 7) + '-01', months: Math.max(minimum, months) };
}

const MONTH_NAMES = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
/** "Aug 2026" for a YYYY-MM-DD date. */
export const monthLabel = (date: string) => `${MONTH_NAMES[Number(date.slice(5, 7)) - 1] ?? ''} ${date.slice(0, 4)}`;
/** "Aug" for a YYYY-MM-DD date. */
export const monthName = (date: string) => MONTH_NAMES[Number(date.slice(5, 7)) - 1] ?? '';
