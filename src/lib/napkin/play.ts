// Pure helpers for the /napkin play page (docs/napkin/spec.md, "Core loop" and "Pages"): where a round
// stands, the answer field's hints and live preview, the keyboard map, the prompt's **emphasis**, and the
// design step's timer, live self-check score and Claude grading's texts.
// src/components/napkin/NapkinGame.tsx holds the state; everything here is plain data in, data out.
import { parseAnswer } from '../napkin-units';
import type {
  NapkinAnswer,
  NapkinDesignReveal,
  NapkinFallback,
  NapkinGrade,
  NapkinHold,
  NapkinQuestion,
  NapkinReveal,
  NapkinRound,
  NapkinRoundSummary,
  NapkinTemplate,
  NapkinTicks,
} from './api';
import { formatUnit } from './format';
import type { NapkinIconName } from './visuals';

/** One scenario in the rail's list. The ids, names and subtitles match internal/napkin/scenarios/scenarios.go. */
export interface NapkinScenario {
  id: string;
  name: string;
  sub: string;
}

/** The four scenarios, in the engine's order (no endpoint lists them; a test checks them against the Go file). */
export const NAPKIN_SCENARIOS: readonly NapkinScenario[] = [
  { id: 'shortener', name: 'URL shortener', sub: 'Create short links, redirect fast.' },
  { id: 'chat', name: 'Chat app', sub: '1:1 and group messages over WebSockets.' },
  { id: 'rides', name: 'Ride-share locations', sub: 'Drivers ping GPS; riders search nearby.' },
  { id: 'leaderboard', name: 'Contest leaderboard', sub: 'Live rankings for coding contests.' },
];

/** The ladder's icon per tier (docs/napkin/spec.md, "Icons"). */
export const TIER_ICONS: Readonly<Record<number, NapkinIconName>> = {
  1: 'id',
  2: 'rate',
  3: 'clock',
  4: 'server',
  5: 'decision',
};

/** Tiers 1–4 have their own drill; tier 5 is the scenarios. */
export const DRILL_TIERS = 4;

/** The round the page opens on when nothing is in progress. */
export const FIRST_DRILL: NapkinTemplate = { kind: 'drill', template: 'tier:1' };

/** Where a round stands on the page: the step shown, and whether its summary is showing instead. */
export interface GameRound {
  round: NapkinRound;
  /** The step shown: the next one to answer, or an answered one whose reveal is up. */
  current: number;
  showSummary: boolean;
}

/** Opens a loaded round on its first unanswered step, or on its summary once every step is answered. */
export function openRound(round: NapkinRound): GameRound {
  const pending = round.steps.findIndex(step => step.reveal === null);
  if (pending >= 0) return { round, current: pending, showSummary: false };
  return { round, current: Math.max(0, round.steps.length - 1), showSummary: round.summary !== null };
}

/** Records the answer to step index: its reveal, the next step's question, and the summary once finished. */
export function applyAnswer(game: GameRound, index: number, answer: NapkinAnswer): GameRound {
  const steps = game.round.steps.map((step, i) => (i === index ? { ...step, reveal: answer.reveal } : step));
  if (answer.next && !steps.some(step => step.question.index === answer.next?.index))
    steps.push({ question: answer.next, reveal: null });
  return {
    ...game,
    round: { ...game.round, steps, summary: answer.summary ?? game.round.summary },
    current: index,
  };
}

/** Moves past the shown reveal: to the next step, or to the summary after the last one. */
export function advance(game: GameRound): GameRound {
  if (game.current + 1 < game.round.steps.length) return { ...game, current: game.current + 1 };
  if (game.round.summary) return { ...game, showSummary: true };
  return game;
}

/** Whether step index is the round's last. */
export const isLastStep = (game: GameRound, index: number) => index + 1 >= game.round.stepCount;

/** A piece of a prompt: plain text, or text the engine marked with **…** (drawn in bold, never as HTML). */
export interface PromptSegment {
  text: string;
  strong: boolean;
}

/** Splits text on **…** pairs. An unpaired ** stays as it is. */
export function emphasis(text: string): PromptSegment[] {
  const out: PromptSegment[] = [];
  let rest = text;
  for (;;) {
    const open = rest.indexOf('**');
    const close = open < 0 ? -1 : rest.indexOf('**', open + 2);
    if (close < 0) break;
    if (open > 0) out.push({ text: rest.slice(0, open), strong: false });
    if (close > open + 2) out.push({ text: rest.slice(open + 2, close), strong: true });
    rest = rest.slice(close + 2);
  }
  if (rest) out.push({ text: rest, strong: false });
  return out;
}

/** The answer field's placeholder for a question. */
export function placeholderFor(question: NapkinQuestion): string {
  switch (question.unit) {
    case 'bytes':
      return 'e.g. 400 GB';
    case 'bitrate':
      return 'e.g. 1.4 Gbps';
    case 'ms':
      return 'e.g. 25 ms';
    case 'int':
      return 'e.g. 7';
    case 'count':
    case 'rate':
    case null:
      return 'e.g. 1.2k, 3e5, 35k';
  }
}

/** The hint under the answer field. */
export const unitHint = (question: NapkinQuestion) =>
  `Answer in ${question.hint || 'numbers'} · suffixes k M B, units KB GB TB, Mbps Gbps, ms s`;

/** The live preview under the field: "= 1.2k/s", how the input was read, or why it is rejected. */
export type AnswerPreview = { ok: true; text: string } | { ok: false; text: string };

/** Reads what has been typed so far; null while the field is empty. */
export function previewAnswer(raw: string, question: NapkinQuestion): AnswerPreview | null {
  if (!raw.trim() || question.unit === null) return null;
  const parsed = parseAnswer(raw, question.unit);
  if (!parsed.ok) return { ok: false, text: parsed.error };
  const value = question.kind === 'int' ? Math.round(parsed.value) : parsed.value;
  return { ok: true, text: `= ${formatUnit(value, question.unit)}${parsed.note ? ` (${parsed.note})` : ''}` };
}

/** The option a key picks on a choice step: 1–3 or A–C. */
export function optionForKey(key: string, optionCount: number): number | null {
  const index = '123abc'.indexOf(key.toLowerCase());
  if (key.length !== 1 || index < 0) return null;
  const option = index % 3;
  return option < optionCount ? option : null;
}

/** The handwritten line under a round's score. */
export function summaryNote(score: number | null): string {
  if (score === null) return 'Previewed. Play it for real when ready.';
  if (score >= 85) return 'Interview-ready on this set. Climb a tier.';
  if (score >= 65) return 'Close. Redo the red rows from memory.';
  return 'Read the worked lines, then run the practice drills on the right.';
}

/** The most characters a design answer takes (play.MaxDesignAnswer). */
export const DESIGN_MAX_CHARS = 3000;

/** Points off per red flag ticked (scenarios.RedFlagPenalty). */
export const RED_FLAG_PENALTY = 10;

/** The optional pacing timer on a design step, and when it turns to the accent. */
export const DESIGN_TIMER_MS = 180_000;
export const DESIGN_TIMER_WARN_MS = 30_000;

/**
 * The live self-check score: the ticked key points' weights minus RED_FLAG_PENALTY per ticked red flag,
 * floor 0, as the server computes it on save. Unknown or repeated ids add nothing.
 */
export function selfCheckScore(rubric: Pick<NapkinDesignReveal, 'points' | 'flags'>, ticked: NapkinTicks): number {
  const points = new Set(ticked.points);
  const flags = new Set(ticked.flags);
  const earned = rubric.points.reduce((sum, point) => sum + (points.has(point.id) ? point.weight : 0), 0);
  const flagged = rubric.flags.filter(flag => flags.has(flag.id)).length;
  return Math.max(0, earned - RED_FLAG_PENALTY * flagged);
}

/** Toggles id in a list of ticked ids, keeping the order ids were ticked in. */
export const toggleTick = (ids: readonly string[], id: string, on: boolean): string[] =>
  on ? (ids.includes(id) ? [...ids] : [...ids, id]) : ids.filter(each => each !== id);

/** The timer's reading: "2:59", or "time · wrap up" at zero. */
export function timerText(left: number): string {
  if (left <= 0) return 'time · wrap up';
  const seconds = Math.ceil(left / 1000);
  return `${String(Math.floor(seconds / 60))}:${String(seconds % 60).padStart(2, '0')}`;
}

/** Replaces step index's reveal, as when a self-check is saved; a new summary replaces the old one. */
export function applyReveal(
  game: GameRound,
  index: number,
  reveal: NapkinReveal,
  summary?: NapkinRoundSummary | null,
): GameRound {
  const steps = game.round.steps.map((step, i) => (i === index ? { ...step, reveal } : step));
  return { ...game, round: { ...game.round, steps, summary: summary ?? game.round.summary } };
}

/** The template that plays the same round again with new numbers. */
export function againTemplate(round: NapkinRound): NapkinTemplate {
  return { kind: round.kind, template: round.template };
}

/** How often the page asks for a design step's grade while Claude grades it (docs/napkin/spec.md, "Flow"). */
export const GRADING_POLL_MS = 2000;

/** How often it asks while grading waits on something that takes minutes or more (off, limit, pause). */
export const HELD_POLL_MS = 30_000;

/** How many polls in a row may fail before the page says it cannot check on the grade. */
export const POLL_ALERT_AFTER = 3;

/** The line above a self-check: why Claude did not grade it. */
export function fallbackText(reason: NapkinFallback): string {
  switch (reason) {
    case 'off':
      return 'AI grading is off · check yourself';
    case 'no_key':
      return 'AI grading needs an API key · check yourself';
    case 'limit':
      return "Today's AI grading limit is used up · check yourself";
  }
}

/** Why a pending grade waits, or a failed one cannot be graded again now; reason is the error behind a pause. */
export function holdText(hold: NapkinHold, reason: string | null = null): string {
  switch (hold) {
    case 'off':
      return 'AI grading is off in the Napkin settings. Turn it on to grade this answer.';
    case 'no_key':
      return 'AI grading needs ANTHROPIC_API_KEY on the server.';
    case 'limit':
      return "Today's AI grading limit is used up. Grading picks up again tomorrow.";
    case 'paused':
      return reason
        ? `AI grading is paused after an error that affects every answer: ${reason.replace(/\.+$/, '')}. It tries again once the pause ends; if the error persists, this answer fails with it.`
        : 'AI grading is paused after an error that affects every answer. It tries again once the pause ends.';
  }
}

/** The line that compares your ticks with Claude's marks: "You ticked 5 · Claude found 3". */
export function tickComparison(ticked: NapkinTicks, grade: NapkinGrade): string {
  const found = grade.points.filter(point => point.mark !== 'miss').length;
  return `You ticked ${String(ticked.points.length)} · Claude found ${String(found)}`;
}

/** Whether a finished round's summary still waits on a grade. */
export const summaryPending = (summary: NapkinRoundSummary | null) => summary?.rows.some(row => row.pending) ?? false;

/** Whether a step's reveal waits on Claude's grade. */
export const gradePending = (reveal: NapkinReveal | null | undefined) => reveal?.design?.status === 'pending';
