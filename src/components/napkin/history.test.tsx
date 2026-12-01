import { readFileSync } from 'node:fs';
import type { ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { z } from 'zod';
import { napkinSchemas } from '../../lib/napkin/api';
import { replayHref } from '../../lib/napkin/history';
import { selfCheckScore } from '../../lib/napkin/play';
import {
  SAMPLE_ANSWER,
  SAMPLE_DESIGN_STEP,
  SAMPLE_HISTORY,
  SAMPLE_QUESTION,
  SAMPLE_REPLAY_ROUND,
} from '../../lib/napkin/samples';
import { HistoryList, HistoryTable } from './NapkinHistory';
import { NapkinNumbersView } from './NapkinNumbers';
import { NapkinReplay, ReplayStep } from './NapkinReplay';
import { RevealPanel } from './RevealPanel';

// /napkin/numbers, /napkin/history and the replay (docs/napkin/spec.md, "Pages"), rendered from the samples
// and from the real API responses in internal/server/testdata/napkin_responses.json.

const render = (node: ReactNode) => renderToStaticMarkup(node);
const text = (html: string) => html.replace(/<[^>]+>/g, '');
const count = (html: string, pattern: RegExp) => html.match(pattern)?.length ?? 0;
const noop = () => undefined;

const responses = z
  .record(z.string(), z.unknown())
  .parse(
    JSON.parse(
      readFileSync(new URL('../../../internal/server/testdata/napkin_responses.json', import.meta.url), 'utf8'),
    ),
  );

describe('NapkinNumbersView', () => {
  const sheet = napkinSchemas.sheet.parse(responses.numbers);

  it('draws every group as its own section with every row', () => {
    const html = render(<NapkinNumbersView sheet={sheet} error={null} />);
    expect(count(html, /<h2/g)).toBe(sheet.groups.length);
    for (const group of sheet.groups) {
      expect(html).toContain(`aria-label="${group.name}"`);
      for (const row of group.rows) expect(text(html)).toContain(row.label);
    }
    expect(text(html)).toContain(`sheet ${sheet.version}`);
  });

  it('says reading it costs nothing and marks no open book', () => {
    const html = text(render(<NapkinNumbersView sheet={sheet} error={null} />));
    expect(html).toContain('no open-book penalty');
    expect(html).not.toMatch(/×0\.75/);
  });

  it('marks Numbers as the current page', () => {
    const html = render(<NapkinNumbersView sheet={sheet} error={null} />);
    expect(html).toMatch(/<a href="\/napkin\/numbers" aria-current="page"/);
    expect(html).toContain('href="/napkin/history"');
  });

  it('shows the loading line, then an error', () => {
    expect(text(render(<NapkinNumbersView sheet={null} error={null} />))).toContain('Loading the sheet…');
    const failed = render(<NapkinNumbersView sheet={null} error="Napkin request failed (500)." />);
    expect(failed).toContain('role="alert"');
    expect(text(failed)).toContain('Napkin request failed (500).');
  });
});

describe('HistoryTable', () => {
  it('lists each round with its score, XP and flags, linked to its replay', () => {
    const html = render(<HistoryTable rounds={SAMPLE_HISTORY.rounds} />);
    expect(count(html, /<tr>/g)).toBe(SAMPLE_HISTORY.rounds.length + 1);
    for (const round of SAMPLE_HISTORY.rounds) {
      expect(html).toContain(`href="${replayHref(round.id)}"`);
      expect(text(html)).toContain(`+${String(round.xp)}`);
    }
    const plain = text(html);
    expect(plain).toContain('open book');
    expect(plain).toContain('self-check 70');
    expect(plain).toContain('preview');
    expect(plain).toContain('—');
    expect(plain).toContain('88');
  });

  it('reads the real history response', () => {
    const page = napkinSchemas.history.parse(responses.history);
    const html = text(render(<HistoryTable rounds={page.rounds} />));
    expect(html).toContain('Drill · Tier 1 Units');
    expect(html).toContain('Scenario · URL shortener');
  });
});

describe('HistoryList', () => {
  it('has an empty state linking to the play page', () => {
    const html = render(
      <HistoryList page={{ rounds: [], nextOffset: null }} error={null} busy={false} onMore={noop} />,
    );
    expect(text(html)).toContain('No finished rounds yet.');
    expect(html).toContain('href="/napkin"');
    expect(html).not.toContain('<table');
  });

  it('offers Load more only while more rounds follow', () => {
    const last = render(<HistoryList page={SAMPLE_HISTORY} error={null} busy={false} onMore={noop} />);
    expect(text(last)).not.toContain('Load more');
    const more = render(
      <HistoryList page={{ ...SAMPLE_HISTORY, nextOffset: 20 }} error={null} busy={false} onMore={noop} />,
    );
    expect(text(more)).toContain('Load more');
  });
});

describe('NapkinReplay', () => {
  it('replays every step with its reveal and no controls', () => {
    const html = render(<NapkinReplay round={SAMPLE_REPLAY_ROUND} />);
    for (let n = 1; n <= SAMPLE_REPLAY_ROUND.stepCount; n++) expect(html).toContain(`aria-label="Step ${String(n)}"`);
    const plain = text(html);
    expect(html).not.toMatch(/>(Next|Finish|Check|Show answer|Same scenario, new numbers|Mixed drill)<\/button>/);
    expect(plain).toContain('Scenario · URL shortener · done');
    expect(plain).toContain('43');
  });

  it('shows the number answer, the picked option and open book', () => {
    const plain = text(render(<NapkinReplay round={SAMPLE_REPLAY_ROUND} />));
    expect(plain).toContain('you 2k/s · answer ≈ 3.47k/s');
    expect(plain).toContain('your pick');
    expect(plain).toContain('correct');
    expect(plain).toContain('open book ×0.75');
  });

  it('shows a design answer with its self-check score and the model answer', () => {
    const plain = text(render(<NapkinReplay round={SAMPLE_REPLAY_ROUND} />));
    expect(plain).toContain('Your capacity sketch');
    expect(plain).toContain('Reads dominate at 100:1');
    expect(plain).toContain('70/100');
    expect(plain).toContain('self-check · not counted');
    expect(plain).toContain('Model answer');
    expect(plain).toContain('An app server crashes halfway through its ID block.');
  });

  it('shows the key-point feedback read-only, with the saved ticks and no Save or Next', () => {
    const html = render(<NapkinReplay round={SAMPLE_REPLAY_ROUND} />);
    const design = SAMPLE_DESIGN_STEP.reveal?.design;
    if (!design) throw new Error('sample design reveal missing');
    expect(selfCheckScore(design, design.ticks)).toBe(design.selfScore);
    const boxes = html.match(/<input[^>]*type="checkbox"[^>]*>/g) ?? [];
    expect(boxes).toHaveLength(design.points.length + design.flags.length);
    expect(boxes.every(box => box.includes('disabled'))).toBe(true);
    expect(boxes.filter(box => box.includes('checked'))).toHaveLength(design.ticks.points.length);
    expect(text(html)).toContain('Self-check saved');
    expect(html).not.toMatch(/>Save self-check<\/button>/);
  });

  it('marks an unsaved self-check as not saved in a replay', () => {
    const step = SAMPLE_DESIGN_STEP;
    const reveal = step.reveal;
    if (reveal?.design?.status !== 'self') throw new Error('sample design reveal is not a self-check');
    const unsaved = {
      ...step,
      reveal: { ...reveal, score: null, design: { ...reveal.design, saved: false, selfScore: null } },
    };
    const plain = text(render(<ReplayStep step={unsaved} stepCount={3} />));
    expect(plain).toContain('Self-check not saved');
    expect(plain).toContain('self-check not saved');
  });

  it.each(['scenarioRound', 'drillRound'])('replays the real %s response', name => {
    const round = napkinSchemas.round.parse(responses[name]);
    const html = render(<NapkinReplay round={round} />);
    expect(count(html, /aria-label="Step \d+"/g)).toBe(round.stepCount);
    expect(html).not.toMatch(/>(Next|Finish|Check|Show answer)<\/button>/);
  });
});

describe('RevealPanel', () => {
  it('has Next only when it is given onNext', () => {
    const replay = render(<RevealPanel question={SAMPLE_QUESTION} reveal={SAMPLE_ANSWER.reveal} />);
    expect(replay).not.toContain('<button');
    const play = render(
      <RevealPanel
        question={SAMPLE_QUESTION}
        reveal={SAMPLE_ANSWER.reveal}
        last={false}
        takeFocus={false}
        onNext={noop}
      />,
    );
    expect(text(play)).toContain('Next');
  });
});
