import type { ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { NAPKIN_FIXTURES as F } from '../../lib/napkin/fixtures';
import type { RevealVisual } from '../../lib/napkin/visuals';
import {
  CapacitySketch,
  CharBoxes,
  ConstraintBars,
  FanLanes,
  LoadMeter,
  LogScale,
  NodeGrid,
  RequestPath,
  RevealVisuals,
  TimeStack,
  UnitChain,
} from '.';

const render = (node: ReactNode) => renderToStaticMarkup(node);
const text = (html: string) => html.replace(/<[^>]+>/g, '').replace(/&#x27;/g, "'");
// The text alternatives of every role="img" element in the markup.
const alts = (html: string) =>
  [...html.matchAll(/role="img"[^>]*?aria-label="([^"]*)"|aria-label="([^"]*)"[^>]*?role="img"/g)].map(m =>
    (m[1] ?? m[2] ?? '').replace(/&#x27;/g, "'").replace(/&amp;/g, '&'),
  );

describe('LogScale', () => {
  it('pins your answer against the truth', () => {
    const html = render(<LogScale visual={F.scale.close} />);
    expect(html).toContain('role="img"');
    expect(text(html)).toContain('you: 1.4k/s');
    expect(text(html)).toContain('1.16k/s');
    for (const tick of ['÷10', '÷2', 'exact', '×3', '×10']) expect(text(html)).toContain(tick);
  });

  it('marks an answer past 10× with an arrow', () => {
    const html = render(<LogScale visual={F.scale.clipped} />);
    expect(text(html)).toContain('you: ◀ 3 ms');
    expect(html).toContain('more than 10× off');
  });
});

describe('TimeStack', () => {
  it('lists every hop with its time and the total', () => {
    const out = text(render(<TimeStack visual={F.stack.path} />));
    expect(out).toContain('total 4 ms');
    expect(out).toContain('Kafka publish → consume');
    expect(out).toContain('3 ms');
  });

  it('shows the time left for app work under a target', () => {
    const html = render(<TimeStack visual={F.stack.under} />);
    const out = text(html);
    expect(out).toContain('target 200 ms');
    expect(out).toContain('left for app work69 ms');
    expect(html).not.toContain('border-dashed border-accent');
  });

  it('tells screen readers the total and the target', () => {
    expect(alts(render(<TimeStack visual={F.stack.under} />))[0]).toMatch(
      /131 ms in all, .*target 200 ms, 69 ms left$/,
    );
    expect(alts(render(<TimeStack visual={F.stack.over} />))[0]).toMatch(
      /110 ms in all, .*target 50 ms, over by 60 ms$/,
    );
  });

  it('says when the time lands exactly on the target', () => {
    const html = render(<TimeStack visual={{ ...F.stack.path, target: 4 }} />);
    const out = text(html);
    expect(alts(html)[0]).toMatch(/4 ms in all, .*target 4 ms, 0 ms left$/);
    expect(out).toContain('left for app work0 ms');
    expect(out).not.toContain('over the target by');
  });

  it('says in words how far over the target it is', () => {
    const html = render(<TimeStack visual={F.stack.over} />);
    expect(text(html)).toContain('over the target by60 ms');
    expect(html).toContain('border-dashed border-accent');
  });
});

describe('FanLanes', () => {
  it('draws both modes on one scale and says which was asked', () => {
    const out = text(render(<FanLanes visual={F.fan.parallel} />));
    expect(out).toContain('Same 12 shards');
    expect(out).toContain('Parallel (asked)');
    expect(out).toContain('≈ 12 ms');
    expect(out).toContain('= 96 ms');
    expect(out).toContain('… 4 more lanes');
    expect(text(render(<FanLanes visual={F.fan.sequential} />))).toContain('Sequential (asked)');
    expect(text(render(<FanLanes visual={{ type: 'fan', shards: 1, latency: 8, parallel: true }} />))).toContain(
      'Same 1 shard, both ways',
    );
  });
});

describe('LoadMeter', () => {
  it('captions the load against one box', () => {
    const out = text(render(<LoadMeter visual={F.meter.light} />));
    expect(out).toContain('writes vs one primary');
    expect(out).toContain('scale ~10k/s');
    expect(out).toContain('max ~20k/s');
    expect(out).toContain('3.5k/s · 18% of one box');
  });

  it.each([
    [F.meter.light, false, '18% of one box'],
    [F.meter.near, true, 'near the limit'],
    [F.meter.over, true, '25× past one box'],
    [F.meter.tiny, false, 'barely registers'],
  ] as const)('accents the fill and caption past the scale mark: %o', (visual, hot, caption) => {
    const html = render(<LoadMeter visual={visual} />);
    expect(html.includes('[--ink:var(--accent)]')).toBe(hot);
    expect(html.includes(`<span class="text-accent">${caption}</span>`)).toBe(hot);
    expect(text(html)).toContain(caption);
  });
});

describe('NodeGrid', () => {
  it('draws one box per node up to 40, then +N', () => {
    const few = render(<NodeGrid visual={F.nodes.few} />);
    expect(text(few)).toContain('6 × cache nodes at 100k ops/s');
    expect(few.match(/<svg/g)).toHaveLength(6);
    const many = render(<NodeGrid visual={F.nodes.many} />);
    expect(many.match(/<svg/g)).toHaveLength(40);
    expect(text(many)).toContain('+17');
  });
});

describe('ConstraintBars', () => {
  it('marks the constraint that sets the count', () => {
    const html = render(<ConstraintBars visual={F.duel.ops} />);
    expect(text(html)).toContain('9 nodes, sets the count');
    expect(alts(html).filter(a => a.endsWith('the longest'))).toHaveLength(1);
    expect(html.match(/bg-accent/g)).toHaveLength(1);
  });
});

describe('CharBoxes', () => {
  it('draws one box per character', () => {
    const html = render(<CharBoxes visual={F.chars.base62} />);
    expect(text(html)).toContain('7 base62 characters, e.g.');
    expect(html.match(/border border-ink/g)).toHaveLength(7);
    expect(text(render(<CharBoxes visual={F.chars.bits} />))).toContain('40 bits, e.g.');
  });

  it('labels what it draws: one in the singular, long codes as truncated', () => {
    expect(text(render(<CharBoxes visual={{ type: 'chars', length: 1, base: 2 }} />))).toContain('1 bit, e.g.');
    const long = render(<CharBoxes visual={{ type: 'chars', length: 100, base: 62 }} />);
    expect(text(long)).toContain('64 base62 characters (first 64 of 100), e.g.');
    expect(long.match(/border border-ink/g)).toHaveLength(64);
  });
});

describe('UnitChain', () => {
  it('chains the terms', () => {
    expect(text(render(<UnitChain visual={F.pipe.nic} />))).toContain('25 Gbps÷ 8 =3.13 GB/s÷ 1 MB =3.13k/s');
  });
});

describe('RequestPath', () => {
  it('starts at the app server and draws a box per hop', () => {
    const html = render(<RequestPath visual={F.path.chat} />);
    expect(html).toContain('aria-label="Request path"');
    expect(html.match(/<li/g)).toHaveLength(4);
    expect(text(html)).toMatch(/^app server/);
    expect(text(html)).toContain("recipient's connection server");
    expect(text(html)).not.toMatch(/\d/);
  });
});

describe('CapacitySketch', () => {
  it('draws clients then each component with count and reason', () => {
    const html = render(<CapacitySketch visual={F.sketch.urlShortener} />);
    expect(html.match(/<li/g)).toHaveLength(5);
    expect(html.match(/ui-box/g)).toHaveLength(4);
    const out = text(html);
    expect(out).toMatch(/^Clients/);
    expect(out).toContain('Cache4 nodesops/s, not memory');
    expect(out).toContain('1 primary + replicas');
  });
});

describe('RevealVisuals', () => {
  it('draws each visual object by its type, in order', () => {
    const visuals: RevealVisual[] = [F.scale.close, F.meter.near, F.nodes.few, F.chars.base62];
    const out = text(render(<RevealVisuals visuals={visuals} />));
    const order = ['you: 1.4k/s', 'near the limit', '6 × cache nodes', '7 base62 characters'].map(s => out.indexOf(s));
    expect(order.every(i => i >= 0)).toBe(true);
    expect([...order].sort((a, b) => a - b)).toEqual(order);
    expect(render(<RevealVisuals visuals={[]} />)).toBe('');
  });

  it('gives every drawing a text alternative', () => {
    const all: RevealVisual[] = [
      ...Object.values(F.scale),
      ...Object.values(F.stack),
      ...Object.values(F.fan),
      ...Object.values(F.meter),
      ...Object.values(F.nodes),
      ...Object.values(F.duel),
      ...Object.values(F.chars),
      ...Object.values(F.pipe),
    ];
    for (const visual of all) {
      const html = render(<RevealVisuals visuals={[visual]} />);
      expect(html.match(/role="img"/g)?.length, visual.type).toBe(alts(html).length);
      expect(alts(html).length, visual.type).toBeGreaterThan(0);
      for (const alt of alts(html)) expect(alt.trim(), visual.type).not.toBe('');
      expect(html, visual.type).not.toMatch(/<div[^>]*aria-hidden="true"/);
    }
  });

  it('describes each drawing in words', () => {
    expect(alts(render(<TimeStack visual={F.stack.path} />))[0]).toContain('4 ms in all, the largest Kafka publish');
    expect(alts(render(<FanLanes visual={F.fan.parallel} />))).toEqual([
      '12 parallel calls, done when the slowest finishes, about 12 ms',
      '12 calls one after another, 96 ms in all',
    ]);
    expect(alts(render(<LoadMeter visual={F.meter.light} />))[0]).toBe(
      'Meter filled to 3.5k/s, scale out near 10k/s, one box tops out near 20k/s',
    );
    expect(alts(render(<NodeGrid visual={F.nodes.few} />))[0]).toBe('6 boxes, one per node');
    expect(alts(render(<UnitChain visual={F.pipe.nic} />))[0]).toBe('25 Gbps ÷ 8 = 3.13 GB/s, ÷ 1 MB = 3.13k/s');
  });

  it('renders every fixture without throwing', () => {
    const all: RevealVisual[] = [
      ...Object.values(F.scale),
      ...Object.values(F.stack),
      ...Object.values(F.fan),
      ...Object.values(F.meter),
      ...Object.values(F.nodes),
      ...Object.values(F.duel),
      ...Object.values(F.chars),
      ...Object.values(F.pipe),
    ];
    expect(render(<RevealVisuals visuals={all} />).length).toBeGreaterThan(0);
  });
});
