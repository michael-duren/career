// Pure helpers for /napkin/history and the Home section (docs/napkin/spec.md, "Pages"): dates in the
// shared 12-hour format, the replay link, and the words for a round's flags and a design step's status.
import { formatDate, formatTime } from '../format';
import type { NapkinHistoryRound, NapkinReveal } from './api';

/** When a round finished: "Nov 18 · 10:30 AM", in the browser's time zone. */
export const roundWhen = (iso: string) => `${formatDate(iso)} · ${formatTime(iso)}`;

/** The history page's link that replays round id. */
export const replayHref = (id: number) => `/napkin/history?round=${String(id)}`;

/** The round id a history URL's query asks to replay, or null for the list. */
export function replayParam(search: string): number | null {
  const raw = new URLSearchParams(search).get('round');
  if (raw === null || !/^[1-9]\d{0,15}$/.test(raw)) return null;
  return Number(raw);
}

/** The flags shown next to a finished round: open book, a design self-check, a preview. */
export function roundFlags(round: Pick<NapkinHistoryRound, 'openBook' | 'selfCheck' | 'score'>): string[] {
  const flags: string[] = [];
  if (round.openBook) flags.push('open book');
  if (round.selfCheck !== null) flags.push(`self-check ${String(round.selfCheck)}`);
  if (round.score === null) flags.push('preview');
  return flags;
}

/** What a replayed design step's grade is: shown, a self-check (saved or not), or Claude's grade and its state. */
export function designStatusText(reveal: NapkinReveal, design: NonNullable<NapkinReveal['design']>): string {
  if (reveal.skipped) return 'shown · not scored';
  switch (design.status) {
    case 'shown':
      return 'shown · not scored';
    case 'self':
      return design.saved && design.selfScore !== null ? 'self-check · not counted' : 'self-check not saved';
    case 'graded':
      return 'graded by Claude';
    case 'pending':
      return 'grading…';
    case 'failed':
      return 'grading failed';
  }
}
