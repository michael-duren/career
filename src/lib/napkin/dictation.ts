// Dictation on the design step (docs/napkin/spec.md, "Dictation"): the limits, the button's clock and where
// the transcript goes in the answer.

/** One clip runs at most 3 minutes; the server's body limit (internal/server/napkin_dictation.go) holds the line. */
export const DICTATION_MAX_MS = 180_000;

/** The recorder stops this far under the server's 3 MiB clip limit, leaving room for the last chunk. */
export const DICTATION_MAX_BYTES = 3 * 1024 * 1024 - 64 * 1024;

/** The tooltip on Dictate while transcription isn't set up. */
export const DICTATION_OFF = 'Dictation needs transcription set up';

/** The recording time on the Stop button: "0:42". */
export function dictationClock(ms: number): string {
  const seconds = Math.max(0, Math.floor(ms / 1000));
  return `${String(Math.floor(seconds / 60))}:${String(seconds % 60).padStart(2, '0')}`;
}

/** The answer with a transcript in place of the selection, and where the cursor goes after it. */
export interface Insertion {
  text: string;
  caret: number;
  /** The transcript was cut to fit the character limit. */
  truncated: boolean;
}

/**
 * insertTranscript puts transcript in place of text[start, end) (the cursor when they are equal), with a space
 * on either side where it would otherwise run into a word, and cuts it to keep the answer within max characters.
 */
export function insertTranscript(text: string, start: number, end: number, transcript: string, max: number): Insertion {
  const from = Math.max(0, Math.min(start, text.length)),
    to = Math.max(from, Math.min(end, text.length));
  const before = text.slice(0, from),
    after = text.slice(to);
  let words = transcript.trim();
  if (!words) return { text, caret: to, truncated: false };
  if (before && !/\s$/.test(before)) words = ` ${words}`;
  if (after && !/^\s/.test(after)) words = `${words} `;
  const room = Math.max(0, max - before.length - after.length);
  const truncated = words.length > room;
  if (truncated) words = words.slice(0, room);
  return { text: before + words + after, caret: before.length + words.length, truncated };
}

/** Shown when a transcript comes back after the answer was sent. */
export const DICTATION_TOO_LATE = 'Answer already sent; the dictated text was not added.';

/**
 * transcriptOutcome puts a returned transcript in the answer through insert, which says whether the answer took
 * it, and returns what to announce and what error to show (empty for none).
 */
export function transcriptOutcome(
  text: string,
  insert: (text: string) => boolean,
): { announce: string; error: string } {
  if (!text) return { announce: '', error: 'No speech was heard. Try again, closer to the mic.' };
  return insert(text) ? { announce: 'Transcript inserted', error: '' } : { announce: '', error: DICTATION_TOO_LATE };
}
