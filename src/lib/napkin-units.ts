// The Napkin math answer parser in TypeScript, for the live "= 1.2k/s" preview under the answer field
// (docs/napkin/spec.md, "Input parser" and "Client parser for the live preview"). It mirrors
// internal/napkin/units.go: the server parses the raw text again and its result is the one that counts.
// Both run the shared fixture internal/napkin/testdata/parse_cases.json, so the two cannot drift.
import type { NapkinUnit } from './napkin/format';

/** An answer read by parseAnswer: the value in the unit's base, and how it was read when that is not obvious. */
export interface ParsedAnswer {
  ok: true;
  value: number;
  /** e.g. "read as Gbps" or "bytes/s × 8"; empty when the input says it all. */
  note: string;
}

/** An answer parseAnswer rejects, with the message shown under the field. */
export interface ParseFailure {
  ok: false;
  error: string;
}

const COUNT_SUFFIX: Readonly<Record<string, number>> = {
  '': 1,
  k: 1e3,
  thousand: 1e3,
  m: 1e6,
  mm: 1e6,
  mil: 1e6,
  million: 1e6,
  b: 1e9,
  bn: 1e9,
  billion: 1e9,
  t: 1e12,
  trillion: 1e12,
};
const BYTE_SUFFIX: Readonly<Record<string, number>> = {
  b: 1,
  kb: 1e3,
  k: 1e3,
  kib: 2 ** 10,
  mb: 1e6,
  mib: 2 ** 20,
  gb: 1e9,
  g: 1e9,
  gib: 2 ** 30,
  tb: 1e12,
  t: 1e12,
  tib: 2 ** 40,
  pb: 1e15,
  pib: 2 ** 50,
};
const BIT_SUFFIX: Readonly<Record<string, number>> = {
  bps: 1,
  kbps: 1e3,
  mbps: 1e6,
  gbps: 1e9,
  tbps: 1e12,
  gb: 1e9,
  g: 1e9,
  mb: 1e6,
  m: 1e6,
};
const MS_SUFFIX: Readonly<Record<string, number>> = {
  '': 1,
  ms: 1,
  msec: 1,
  s: 1000,
  sec: 1000,
  secs: 1000,
  us: 0.001,
  µs: 0.001,
  min: 60000,
};

const BITS_PER_BYTE = 8;
const ANSWER = /^([0-9]*\.?[0-9]+(?:e[+-]?[0-9]+)?)\s*(.*)$/i;
const PER_SECOND = /\s*(\/s|\/sec|per second|qps|rps|ops|req\/s|msgs?\/s|tps)$/;

const fail = (error: string): ParseFailure => ({ ok: false, error });
const unknownUnit = (given: string) => fail(`Unknown unit "${given}"`);

function lookup(table: Readonly<Record<string, number>>, key: string): number | undefined {
  return Object.hasOwn(table, key) ? table[key] : undefined;
}

function finite(value: number, note: string, unit: NapkinUnit): ParsedAnswer | ParseFailure {
  if (!Number.isFinite(value)) return fail(unit === 'int' ? 'Type a whole number' : 'That number is too large');
  return { ok: true, value, note };
}

function kindName(unit: NapkinUnit): string {
  if (unit === 'ms') return 'time';
  if (unit === 'bitrate') return 'bitrate';
  return 'count';
}

/**
 * Reads a typed answer such as "1.2k", "35k/s", "64 TiB", "2 GB/s" or "25 ms" as a value of the unit.
 * On a bitrate question a bare number is Gbps and bytes per second become bits; on a time question a
 * bare number is milliseconds; on a size question a bare number is rejected.
 */
export function parseAnswer(raw: string, unit: NapkinUnit): ParsedAnswer | ParseFailure {
  // Strip the separators and approximation marks before trimming, as the Go parser does, so "≈ 3.5M" reads.
  const s = raw
    .replace(/[,_~≈]/g, '')
    .trim()
    .split(/\s+/)
    .join(' ');
  if (!s) return fail('Type an answer');
  const m = ANSWER.exec(s);
  const digits = m?.[1];
  if (!m || digits === undefined) return fail('Start with a number, like 1.2k or 3e5');
  const num = parseFloat(digits);
  const given = (m[2] ?? '').trim();

  if (unit === 'bitrate' && given.endsWith('B/s')) {
    const mult = lookup(BYTE_SUFFIX, given.slice(0, -2).toLowerCase());
    if (mult === undefined) return unknownUnit(given);
    return finite(num * mult * BITS_PER_BYTE, 'bytes/s × 8', unit);
  }

  const suffix = given.toLowerCase().replace(PER_SECOND, '').trim();
  let table: Readonly<Record<string, number>>;
  switch (unit) {
    case 'bytes':
      if (suffix === '') return fail('Add a unit, like 400 GB');
      table = BYTE_SUFFIX;
      break;
    case 'bitrate':
      if (suffix === '') return finite(num * 1e9, 'read as Gbps', unit);
      table = BIT_SUFFIX;
      break;
    case 'ms':
      table = MS_SUFFIX;
      break;
    case 'count':
    case 'rate':
    case 'int':
      table = COUNT_SUFFIX;
      break;
  }
  const mult = lookup(table, suffix);
  if (mult === undefined) {
    if (unit !== 'bytes' && lookup(BYTE_SUFFIX, suffix) !== undefined && suffix.length > 1)
      return fail(`That looks like bytes; this answer is a ${kindName(unit)}`);
    return unknownUnit(given);
  }
  return finite(num * mult, '', unit);
}
