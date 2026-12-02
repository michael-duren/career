import { describe, expect, it } from 'vitest';
import { NAPKIN_FIXTURES as F } from './fixtures';
import { formatBits, formatBytes, formatCount, formatMs, formatRate, formatUnit, sig } from './format';
import {
  charsSample,
  duelLayout,
  fanLayout,
  MAX_FAN_LANES,
  MAX_NODES,
  meterLayout,
  nodesLayout,
  pipeTerms,
  scaleLayout,
  stackLayout,
} from './visuals';

describe('formatters', () => {
  it.each([
    [sig(1234), '1234'],
    [sig(12.34), '12.3'],
    [sig(1.234), '1.23'],
    [sig(0.0123), '0.012'],
    [sig(0), '0'],
    [formatCount(1157), '1.16k'],
    [formatCount(3.5e12), '3.5T'],
    [formatRate(3500), '3.5k/s'],
    [formatBytes(4e11), '400 GB'],
    [formatBytes(100), '100 B'],
    [formatBits(2.5e10), '25 Gbps'],
    [formatBits(800), '800 bps'],
    [formatMs(1.5), '1.5 ms'],
    [formatMs(250.4), '250 ms'],
    [formatMs(1500), '1.5 s'],
    [formatCount(999_999), '1M'],
    [formatCount(999.6), '1k'],
    [formatCount(999.4), '999'],
    [formatCount(-999_999), '-1M'],
    [formatCount(999.6e12), '1000T'],
    [formatRate(999_999), '1M/s'],
    [formatBytes(999.6), '1 KB'],
    [formatBytes(999_999), '1 MB'],
    [formatBits(999.6), '1 Kbps'],
    [formatBits(999.6e9), '1 Tbps'],
    [formatMs(999.6), '1 s'],
    [formatMs(999.4), '999 ms'],
    [formatMs(999.5), '1 s'],
    [formatCount(999.5), '1k'],
    [formatCount(999_500), '1M'],
    [formatCount(-999.5), '-999'],
    [formatUnit(7, 'int'), '7'],
    [formatUnit(2e6, 'count'), '2M'],
  ])('%s is %s', (got, want) => {
    expect(got).toBe(want);
  });
});

describe('scaleLayout', () => {
  it('centers the truth and spreads ÷10 … ×10 across the width', () => {
    const layout = scaleLayout({ ...F.scale.close, value: F.scale.close.truth });
    expect(layout.pin).toBe(50);
    expect(layout.ticks.at(0)?.pos).toBeCloseTo(5);
    expect(layout.ticks.at(-1)?.pos).toBeCloseTo(95);
    expect(layout.clipped).toBeNull();
  });

  it('draws the full-credit band and zero lines only inside 10×', () => {
    const layout = scaleLayout(F.scale.clipped);
    expect(layout.band.from).toBeLessThan(50);
    expect(layout.band.to).toBeGreaterThan(50);
    expect(layout.zeroLines).toHaveLength(2);
    expect(scaleLayout(F.scale.close).zeroLines).toEqual([]);
  });

  it('clamps an answer past 10× to the edge, keeping its label inside', () => {
    const low = scaleLayout(F.scale.clipped);
    expect(low.clipped).toBe('low');
    expect(low.pin).toBeCloseTo(5);
    expect(low.labelPos).toBe(14);
    expect(scaleLayout({ ...F.scale.close, value: 1e9 }).clipped).toBe('high');
    expect(scaleLayout({ ...F.scale.close, value: 0 }).clipped).toBe('low');
  });
});

describe('stackLayout', () => {
  it('splits the bar by time and marks the largest hop', () => {
    const layout = stackLayout(F.stack.path);
    expect(layout.total).toBe(4);
    expect(layout.segments.map(s => s.big)).toEqual([false, true, false]);
    expect(layout.segments[1]?.width).toBeCloseTo(75);
    expect(layout.targetPos).toBeNull();
  });

  it('shows the time left under a target', () => {
    const layout = stackLayout(F.stack.under);
    expect(layout.left).toBe(69);
    expect(layout.over).toBe(0);
    expect(layout.targetPos).toBe(100);
  });

  it('shows the time over a target', () => {
    const layout = stackLayout(F.stack.over);
    expect(layout.over).toBe(60);
    expect(layout.left).toBe(0);
    expect(layout.targetPos).toBeCloseTo((50 / 110) * 100);
  });
});

describe('fanLayout', () => {
  it('caps the lanes and makes the last the slowest', () => {
    const layout = fanLayout(F.fan.parallel);
    expect(layout.lanes).toHaveLength(MAX_FAN_LANES);
    expect(layout.hiddenLanes).toBe(4);
    expect(Math.max(...layout.lanes)).toBe(layout.lanes.at(-1));
    expect(layout.parallelMs).toBe(12);
    expect(layout.sequentialMs).toBe(96);
  });

  it('draws one sequential block per call across the full width', () => {
    const layout = fanLayout(F.fan.sequential);
    expect(layout.calls).toBe(5);
    expect(layout.callWidth * layout.calls).toBeCloseTo(100);
  });

  it('never makes one shard slower in parallel than in sequence', () => {
    const layout = fanLayout({ type: 'fan', shards: 1, latency: 8, parallel: true });
    expect(layout.parallelMs).toBe(8);
    expect(layout.sequentialMs).toBe(8);
    expect(layout.lanes).toEqual([100]);
    expect(layout.hiddenLanes).toBe(0);
  });
});

describe('meterLayout', () => {
  it.each([
    [F.meter.light, 'ok', '18% of one box'],
    [F.meter.near, 'warn', 'near the limit'],
    [F.meter.over, 'over', '25× past one box'],
    [F.meter.tiny, 'ok', 'barely registers'],
  ] as const)('%o is %s: %s', (visual, state, caption) => {
    const layout = meterLayout(visual);
    expect(layout.state).toBe(state);
    expect(layout.caption).toBe(caption);
    expect(layout.fill).toBeGreaterThan(0);
    expect(layout.fill).toBeLessThanOrEqual(100);
    expect(layout.warnPos).toBeLessThan(layout.maxPos);
  });
});

describe('small layouts', () => {
  it('shows up to 40 nodes, then counts the rest', () => {
    expect(nodesLayout(F.nodes.few)).toEqual({ shown: 6, more: 0 });
    expect(nodesLayout(F.nodes.many)).toEqual({ shown: MAX_NODES, more: 17 });
  });

  it('makes the constraint needing the most nodes win', () => {
    const rows = duelLayout(F.duel.ops);
    expect(rows.map(r => r.win)).toEqual([false, true]);
    expect(rows[1]?.width).toBe(100);
  });

  it('draws a stable sample code from the base alphabet', () => {
    const code = charsSample(F.chars.base62);
    expect(code).toHaveLength(7);
    expect(charsSample(F.chars.base62)).toEqual(code);
    expect(charsSample(F.chars.bits).every(c => c === '0' || c === '1')).toBe(true);
    expect(new Set(charsSample(F.chars.bits)).size).toBe(2);
  });

  it('chains a NIC to responses per second', () => {
    expect(pipeTerms(F.pipe.nic)).toEqual({ link: '25 Gbps', bytes: '3.13 GB/s', size: '1 MB', rate: '3.13k/s' });
  });
});
