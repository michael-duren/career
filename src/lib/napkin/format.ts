// Display formatters for Napkin math values, ported from the prototype (docs/napkin/reference/poc.html,
// "formatting"). They only draw values the API already computed; the Go engine (internal/napkin, see
// docs/napkin/spec.md "Architecture") keeps the same rules.

/** The unit a Napkin value is drawn in. */
export type NapkinUnit = 'count' | 'rate' | 'bytes' | 'bitrate' | 'ms' | 'int';

function trim(n: number, digits: number): string {
  return String(Number(n.toFixed(digits)));
}

/** Rounds for display: whole numbers from 100, one decimal from 10, two decimals from 1, else two significant digits: 1234 → "1234", 12.34 → "12.3", 1.234 → "1.23", 0.0123 → "0.012". */
export function sig(n: number): string {
  const a = Math.abs(n);
  if (a >= 100) return String(Math.round(n));
  if (a >= 10) return trim(n, 1);
  if (a >= 1) return trim(n, 2);
  if (a === 0) return '0';
  return String(Number(n.toPrecision(2)));
}

// scaled picks the largest step n reaches (steps run largest first, then base with no scaling) and
// moves up one step when the value rounds to 1000, so 999,999 reads "1M", not "1000k". The largest
// step has none above it: 999.6e12 stays "1000T".
function scaled(n: number, steps: readonly (readonly [number, string])[], base = ''): string {
  const all: readonly (readonly [number, string])[] = [...steps, [1, base]];
  let i = all.findIndex(([value]) => Math.abs(n) >= value);
  if (i < 0) i = all.length - 1;
  const at = (k: number) => all[k] ?? [1, base];
  if (i > 0 && Math.abs(Math.round(n / at(i)[0])) >= 1000) i -= 1;
  const [value, suffix] = at(i);
  return sig(n / value) + suffix;
}

const COUNT_STEPS = [
  [1e12, 'T'],
  [1e9, 'B'],
  [1e6, 'M'],
  [1e3, 'k'],
] as const;
const BYTE_STEPS = [
  [1e15, ' PB'],
  [1e12, ' TB'],
  [1e9, ' GB'],
  [1e6, ' MB'],
  [1e3, ' KB'],
] as const;
const BIT_STEPS = [
  [1e12, ' Tbps'],
  [1e9, ' Gbps'],
  [1e6, ' Mbps'],
  [1e3, ' Kbps'],
] as const;

/** A count with a k/M/B/T suffix: 1500 → "1.5k". */
export const formatCount = (n: number) => scaled(n, COUNT_STEPS);
/** A per-second rate: 1500 → "1.5k/s". */
export const formatRate = (n: number) => `${formatCount(n)}/s`;
/** Bytes in SI units: 4e11 → "400 GB". */
export const formatBytes = (n: number) => scaled(n, BYTE_STEPS, ' B');
/** Bits per second: 2.5e10 → "25 Gbps". */
export const formatBits = (n: number) => scaled(n, BIT_STEPS, ' bps');

/** Milliseconds, switching to seconds once they round to 1000: 1.5 → "1.5 ms", 250 → "250 ms", 999.6 → "1 s", 1500 → "1.5 s". */
export function formatMs(n: number): string {
  if (Math.round(n) >= 1000) return `${sig(n / 1000)} s`;
  return `${n < 10 ? trim(n, 1) : String(Math.round(n))} ms`;
}

/** A value in its unit. */
export function formatUnit(value: number, unit: NapkinUnit): string {
  switch (unit) {
    case 'rate':
      return formatRate(value);
    case 'bytes':
      return formatBytes(value);
    case 'bitrate':
      return formatBits(value);
    case 'ms':
      return formatMs(value);
    case 'int':
      return String(value);
    case 'count':
      return formatCount(value);
  }
}
