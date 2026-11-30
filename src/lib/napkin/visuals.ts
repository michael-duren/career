// Napkin math visual objects (docs/napkin/spec.md, "Visuals") and the layout math that draws them.
// The API sends each visual as a typed object on the reveal; the client only lays it out and never
// computes an answer. Names and fields follow docs/napkin/spec.md ("Visuals", "Architecture").
import { formatBytes, formatRate, sig, type NapkinUnit } from './format';

/** Icons a visual can name; src/components/napkin/NapkinIcon.tsx maps each to a line icon. */
export type NapkinIconName =
  | 'database'
  | 'cache'
  | 'server'
  | 'cpu'
  | 'queue'
  | 'clock'
  | 'rate'
  | 'globe'
  | 'users'
  | 'connection'
  | 'wire'
  | 'id'
  | 'size'
  | 'decision'
  | 'pen'
  | 'mic';

/** Log scale: your answer against the true value, for every number answer. */
export interface ScaleVisual {
  type: 'scale';
  /** Your answer, parsed by the server. */
  value: number;
  truth: number;
  /** Full credit while max(value/truth, truth/value) ≤ full. */
  full: number;
  /** No credit from this ratio on. */
  zero: number;
  unit: NapkinUnit;
}

/** One hop of a request: what it is, how long it takes and its icon. */
export interface TimedHop {
  label: string;
  ms: number;
  icon: NapkinIconName;
}

/** Time stack: where the time of a request goes, optionally against a target. */
export interface StackVisual {
  type: 'stack';
  hops: TimedHop[];
  /** A latency target (p99 budget) in ms. */
  target?: number;
}

/** Fan-out lanes: the same shards called in parallel and one after another. */
export interface FanVisual {
  type: 'fan';
  shards: number;
  /** Time of one shard call in ms. */
  latency: number;
  /** Whether the question asked about the parallel fan-out. */
  parallel: boolean;
}

/** Load meter: a load against one box's scale-out mark and its maximum. */
export interface MeterVisual {
  type: 'meter';
  value: number;
  /** Where you would scale out ("scale ~X"). */
  warn: number;
  /** What one box can take ("max ~Y"). */
  max: number;
  unit: NapkinUnit;
  label: string;
}

/** Node grid: how many boxes an answer needs. */
export interface NodesVisual {
  type: 'nodes';
  count: number;
  icon: NapkinIconName;
  /** What each node is, e.g. "cache nodes at 100k ops/s". */
  label: string;
}

/** One constraint and the node count it needs. */
export interface Constraint {
  label: string;
  nodes: number;
  icon: NapkinIconName;
}

/** Constraint bars: nodes needed by each constraint (memory vs ops/s); the largest binds. */
export interface DuelVisual {
  type: 'duel';
  constraints: Constraint[];
}

/** Character boxes: a code of the right length in base 2 (bits) up to base 62. */
export interface CharsVisual {
  type: 'chars';
  length: number;
  base: number;
}

/** Unit chain: a NIC's bits per second to bytes per second to responses per second. */
export interface PipeVisual {
  type: 'pipe';
  gbps: number;
  /** Response size in bytes. */
  size: number;
}

/** Any visual a reveal can carry. */
export type RevealVisual =
  ScaleVisual | StackVisual | FanVisual | MeterVisual | NodesVisual | DuelVisual | CharsVisual | PipeVisual;

/** One hop of a request path, drawn before answering (no numbers). */
export interface PathHop {
  label: string;
  icon: NapkinIconName;
}

/** Request path: the hops of a latency question after the app server. */
export interface RequestPath {
  type: 'path';
  hops: PathHop[];
}

/** One component of a capacity sketch: its count and what sets it. */
export interface SketchComponent {
  name: string;
  /** e.g. "4 nodes" or "1 primary + replicas". */
  count: string;
  /** Handwritten: what sets the count, e.g. "ops/s, not memory". */
  reason: string;
  icon: NapkinIconName;
}

/** Capacity sketch: the end of a scenario, clients then each component. */
export interface CapacitySketch {
  type: 'sketch';
  components: SketchComponent[];
}

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));
const positive = (v: number) => Number.isFinite(v) && v > 0;

/** The log-scale axis: ÷10 … ×10 around the true value. */
export const SCALE_TICKS = [
  { ratio: 0.1, label: '÷10' },
  { ratio: 1 / 3, label: '÷3' },
  { ratio: 0.5, label: '÷2' },
  { ratio: 1, label: 'exact' },
  { ratio: 2, label: '×2' },
  { ratio: 3, label: '×3' },
  { ratio: 10, label: '×10' },
] as const;

/** Where the scale's ends sit, in percent of its width. */
const SCALE_EDGE = 5;

/** Positions are percent of the scale's width. */
export interface ScaleLayout {
  ticks: { pos: number; label: string }[];
  band: { from: number; to: number };
  /** Dashed zero-credit lines, drawn only when zero credit starts inside 10×. */
  zeroLines: number[];
  pin: number;
  /** Your answer is past 10× and drawn clamped at the edge. */
  clipped: 'low' | 'high' | null;
  /** Where the "you:" label is centered, kept inside the drawing. */
  labelPos: number;
}

/** Lays out a log scale. A non-positive value pins to the low edge. */
export function scaleLayout(v: ScaleVisual): ScaleLayout {
  const span = 50 - SCALE_EDGE;
  const pos = (x: number) => 50 + clamp(positive(x) ? Math.log10(x / v.truth) : -Infinity, -1, 1) * span;
  const log = positive(v.value) ? Math.log10(v.value / v.truth) : -Infinity;
  const pin = pos(v.value);
  return {
    ticks: SCALE_TICKS.map(t => ({ pos: pos(t.ratio * v.truth), label: t.label })),
    band: { from: pos(v.truth / v.full), to: pos(v.truth * v.full) },
    zeroLines: v.zero < 10 ? [pos(v.truth / v.zero), pos(v.truth * v.zero)] : [],
    pin,
    clipped: log > 1 ? 'high' : log < -1 ? 'low' : null,
    labelPos: clamp(pin, 14, 86),
  };
}

export interface StackSegment extends TimedHop {
  /** Width in percent of the bar. */
  width: number;
  /** The largest hop, drawn in the accent. */
  big: boolean;
}

export interface StackLayout {
  segments: StackSegment[];
  total: number;
  /** Time left under the target, 0 when none or over. */
  left: number;
  leftWidth: number;
  /** Time over the target, 0 when none or under. */
  over: number;
  /** The target line in percent of the bar, null without a target. */
  targetPos: number | null;
}

/** Splits the bar by hop in proportion to time; the bar spans the larger of the total and the target. */
export function stackLayout(v: StackVisual): StackLayout {
  const total = v.hops.reduce((sum, h) => sum + h.ms, 0);
  const target = v.target !== undefined && positive(v.target) ? v.target : null;
  const span = Math.max(total, target ?? 0);
  const big = v.hops.reduce((best, h, i, all) => (h.ms > (all[best]?.ms ?? -Infinity) ? i : best), 0);
  const pct = (ms: number) => (span > 0 ? (ms / span) * 100 : 0);
  const left = target !== null && target > total ? target - total : 0;
  return {
    segments: v.hops.map((h, i) => ({ ...h, width: Math.max(0.8, pct(h.ms)), big: i === big })),
    total,
    left,
    leftWidth: pct(left),
    over: target !== null && total > target ? total - target : 0,
    targetPos: target === null ? null : pct(target),
  };
}

/** Parallel lanes drawn before the rest are summarized. */
export const MAX_FAN_LANES = 8;

export interface FanLayout {
  /** Each drawn parallel lane's width in percent of the sequential total; the last is the slowest. */
  lanes: number[];
  hiddenLanes: number;
  /** One sequential call's width in percent. */
  callWidth: number;
  calls: number;
  parallelMs: number;
  sequentialMs: number;
}

/**
 * Lays out fan-out lanes on one time scale. Parallel calls finish at the slowest one, about 1.5× a
 * typical call (the prototype's rule) but never later than the same calls in sequence; sequential
 * calls add up.
 */
export function fanLayout(v: FanVisual): FanLayout {
  const shards = Math.max(1, Math.floor(v.shards));
  const sequentialMs = shards * v.latency;
  const parallelMs = Math.min(v.latency * 1.5, sequentialMs);
  const rows = Math.min(shards, MAX_FAN_LANES);
  const pct = (ms: number) => (sequentialMs > 0 ? Math.min(100, (ms / sequentialMs) * 100) : 0);
  // Fixed jitter (0.75–1.2× a call) so lanes look like real calls and render the same every time.
  const lanes = Array.from({ length: rows }, (_, j) =>
    pct(j === rows - 1 ? parallelMs : v.latency * (0.75 + ((j * 37) % 10) / 20)),
  );
  return {
    lanes,
    hiddenLanes: shards - rows,
    callWidth: pct(v.latency),
    calls: shards,
    parallelMs,
    sequentialMs,
  };
}

export type MeterState = 'ok' | 'warn' | 'over';

export interface MeterLayout {
  /** Fill width in percent. */
  fill: number;
  warnPos: number;
  maxPos: number;
  state: MeterState;
  /** "2.5× past one box", "near the limit", "35% of one box" or "barely registers". */
  caption: string;
}

/** Lays out a load meter. The track runs 12% past the larger of the load and the max. */
export function meterLayout(v: MeterVisual): MeterLayout {
  const span = Math.max(v.value, v.max) * 1.12;
  const pct = (x: number) => (span > 0 ? clamp((x / span) * 100, 0, 100) : 0);
  const state: MeterState = v.value > v.max ? 'over' : v.value > v.warn ? 'warn' : 'ok';
  const share = v.max > 0 ? v.value / v.max : 0;
  let caption: string;
  if (state === 'over') caption = `${sig(share)}× past one box`;
  else if (state === 'warn') caption = 'near the limit';
  else if (share < 0.01) caption = 'barely registers';
  else caption = `${String(Math.round(share * 100))}% of one box`;
  return { fill: Math.max(0.6, pct(v.value)), warnPos: pct(v.warn), maxPos: pct(v.max), state, caption };
}

/** Nodes drawn before the rest show as "+N". */
export const MAX_NODES = 40;

/** How many node icons to draw and how many to count as "+N". */
export function nodesLayout(v: NodesVisual): { shown: number; more: number } {
  const count = Math.max(0, Math.floor(v.count));
  const shown = Math.min(count, MAX_NODES);
  return { shown, more: count - shown };
}

/** Constraint rows with bar widths; the constraint needing the most nodes wins (binds). */
export function duelLayout(v: DuelVisual): (Constraint & { width: number; win: boolean })[] {
  const max = Math.max(0, ...v.constraints.map(c => c.nodes));
  return v.constraints.map(c => ({
    ...c,
    width: max > 0 ? Math.max(3, (c.nodes / max) * 100) : 3,
    win: max > 0 && c.nodes === max,
  }));
}

const BASE62 = '0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz';
/** Character boxes drawn at most; longer codes are not realistic answers. */
export const MAX_CHARS = 64;

/** The base the boxes are drawn in, clamped to 2–62. */
export const charsBase = (v: CharsVisual) => clamp(Math.floor(v.base), 2, 62);

/**
 * A sample code of the visual's length (at most MAX_CHARS), the same on every render so server and
 * client markup match.
 */
export function charsSample(v: CharsVisual): string[] {
  const alphabet = BASE62.slice(0, charsBase(v));
  const length = clamp(Math.floor(v.length), 0, MAX_CHARS);
  let seed = length * 7919 + alphabet.length;
  return Array.from({ length }, () => {
    seed = (Math.imul(seed, 1103515245) + 12345) >>> 0;
    return alphabet.charAt((seed >>> 16) % alphabet.length);
  });
}

/** The chain's terms: `25 Gbps ÷ 8 = 3.1 GB/s ÷ 1 MB = 3.1k/s`. */
export function pipeTerms(v: PipeVisual): { link: string; bytes: string; size: string; rate: string } {
  const bytesPerSecond = (v.gbps * 1e9) / 8;
  return {
    link: `${sig(v.gbps)} Gbps`,
    bytes: `${formatBytes(bytesPerSecond)}/s`,
    size: formatBytes(v.size),
    rate: v.size > 0 ? formatRate(bytesPerSecond / v.size) : '—',
  };
}
