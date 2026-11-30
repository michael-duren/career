import type { ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { NapkinProgress, NapkinQuestion, NapkinReveal } from '../../lib/napkin/api';
import {
  SAMPLE_ANSWER,
  SAMPLE_PATH_QUESTION,
  SAMPLE_QUESTION,
  SAMPLE_ROUND,
  SAMPLE_SUMMARY,
  SAMPLE_VISUAL_ROUND,
} from '../../lib/napkin/samples';
import { Emphasis } from './Emphasis';
import { NapkinRail } from './NapkinRail';
import { NapkinStep } from './NapkinStep';
import { ChoiceAnswer, QuestionHead, ScenarioFacts } from './QuestionParts';
import { RevealPanel } from './RevealPanel';
import { RoundSummary } from './RoundSummary';

const render = (node: ReactNode) => renderToStaticMarkup(node);
const text = (html: string) => html.replace(/<[^>]+>/g, '');
const noop = () => undefined;
function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('sample value missing');
  return value;
}

const CHOICE: NapkinQuestion = {
  ...SAMPLE_QUESTION,
  kind: 'choice',
  unit: null,
  answerKind: 'Decision',
  icon: 'database',
  options: ['Yes: put a queue in front.', 'No: one primary takes it.', 'Yes: shard by short code.'],
};

const CHOICE_REVEAL: NapkinReveal = {
  ...SAMPLE_ANSWER.reveal,
  score: 0,
  points: 0,
  verdict: { text: 'Not quite', bad: true },
  number: null,
  choice: {
    picked: 0,
    options: [
      { label: 'Yes: put a queue in front.', correct: false, note: 'Over-engineering.' },
      { label: 'No: one primary takes it.', correct: true, note: 'Right: under 10–20k simple writes/s.' },
      { label: 'Yes: shard by short code.', correct: false, note: 'Sharding 2 TB is premature.' },
    ],
  },
  visuals: [],
};

describe('Emphasis', () => {
  it('draws **…** as strong text and escapes markup', () => {
    const html = render(<Emphasis text="cache hit, **same AZ**? <script>x</script>" />);
    expect(html).toContain('<strong class="font-mono font-medium">same AZ</strong>');
    expect(html).not.toContain('<script>');
    expect(html).toContain('&lt;script&gt;');
  });
});

describe('a question', () => {
  it('shows the kind of answer, skill and tier, and the open-book chip', () => {
    const out = text(render(<QuestionHead question={SAMPLE_QUESTION} openBook />));
    expect(out).toContain('Rate · per second');
    expect(out).toContain('Peak rate');
    expect(out).toContain('Tier 5');
    expect(out).toContain('Open book ×0.75');
  });

  it('lists the scenario facts', () => {
    const out = text(render(<ScenarioFacts round={SAMPLE_ROUND} />));
    expect(out).toContain('URL shortener');
    expect(out).toContain('New links/day');
    expect(out).toContain('1 ms · 16 cores');
  });

  it('draws the request path and the answer field with its hint', () => {
    const html = render(
      <NapkinStep
        round={SAMPLE_VISUAL_ROUND}
        index={1}
        last={false}
        openBook={false}
        busy={false}
        error={null}
        focus={null}
        onAnswer={noop}
        onEdit={noop}
        onNext={noop}
      />,
    );
    expect(html).toContain('aria-label="Request path"');
    expect(text(html)).toContain('read from the cache');
    expect(html).toContain('placeholder="e.g. 25 ms"');
    expect(text(html)).toContain(SAMPLE_PATH_QUESTION.hint);
    expect(text(html)).toContain('Show answer');
    expect(html).not.toContain('aria-label="Answer"');
  });

  it('marks the correct option and a wrong pick once answered', () => {
    const html = render(
      <ChoiceAnswer
        question={CHOICE}
        reveal={CHOICE_REVEAL}
        picked={null}
        busy={false}
        takeFocus={false}
        onPick={noop}
        onCheck={noop}
        onSkip={noop}
      />,
    );
    expect(html).toContain('line-through');
    expect(text(html)).toContain('correct');
    expect(text(html)).toContain('your pick');
    expect(text(html)).toContain('Right: under 10–20k simple writes/s.');
    expect(text(html)).toContain('Over-engineering.');
    expect(text(html)).not.toContain('Sharding 2 TB is premature.');
    expect(text(html)).not.toContain('Check');
  });

  it('offers Check only once an option is picked', () => {
    const props = {
      question: CHOICE,
      reveal: null,
      busy: false,
      takeFocus: false,
      onPick: noop,
      onCheck: noop,
      onSkip: noop,
    };
    expect(render(<ChoiceAnswer {...props} picked={null} />)).toMatch(/disabled="">Check/);
    expect(render(<ChoiceAnswer {...props} picked={1} />)).not.toMatch(/disabled="">Check/);
    expect(render(<ChoiceAnswer {...props} picked={1} />)).toContain('aria-pressed="true"');
  });
});

describe('RevealPanel', () => {
  it('shows the score, verdict, comparison, visuals, worked lines and numbers to know', () => {
    const out = text(
      render(
        <RevealPanel
          question={SAMPLE_QUESTION}
          reveal={SAMPLE_ANSWER.reveal}
          last={false}
          takeFocus={false}
          onNext={noop}
        />,
      ),
    );
    expect(out).toContain('86/100');
    expect(out).toContain('Within 2×');
    expect(out).toContain('you 2k/s · answer ≈ 3.47k/s · +26 XP');
    expect(out).toContain('you: 2k/s');
    expect(out).toContain('writes vs one primary');
    expect(out).toContain('× 3 ≈ 3.47k/s');
    expect(out).toContain('KNOW · 86,400 s/day ≈ 10⁵');
    expect(out).toContain('Next');
  });

  it('gives the answer of a skipped step without a score', () => {
    const skipped: NapkinReveal = {
      ...SAMPLE_ANSWER.reveal,
      skipped: true,
      score: null,
      points: 0,
      verdict: null,
      visuals: [],
    };
    const out = text(
      render(<RevealPanel question={SAMPLE_QUESTION} reveal={skipped} last takeFocus={false} onNext={noop} />),
    );
    expect(out).toContain('Answer: ≈ 3.47k/s');
    expect(out).toContain('skipped · not scored');
    expect(out).not.toContain('/100');
    expect(out).toContain('Finish');
  });

  it('gives the accepted range of a whole-number answer', () => {
    const question: NapkinQuestion = { ...SAMPLE_QUESTION, kind: 'int', unit: 'int' };
    const reveal: NapkinReveal = {
      ...SAMPLE_ANSWER.reveal,
      verdict: { text: 'Off', bad: true },
      number: { ...must(SAMPLE_ANSWER.reveal.number), valueText: '2', truthText: '4', accepted: { lo: 3, hi: 6 } },
    };
    const out = text(render(<RevealPanel question={question} reveal={reveal} last takeFocus={false} onNext={noop} />));
    expect(out).toContain('you 2 · answer 4 (accepted 3–6)');
  });
});

describe('RoundSummary', () => {
  it('shows the average, XP, the capacity sketch and a row per step', () => {
    const html = render(
      <RoundSummary
        round={SAMPLE_ROUND}
        summary={SAMPLE_SUMMARY}
        busy={false}
        takeFocus={false}
        onAgain={noop}
        onMixed={noop}
      />,
    );
    const out = text(html);
    expect(out).toContain('Scenario · URL shortener · done');
    expect(out).toContain('86 avg');
    expect(out).toContain('+26');
    expect(out).toContain('Interview-ready on this set. Climb a tier.');
    expect(html).toContain('aria-label="Capacity sketch"');
    expect(out).toContain('1 primary + replicas');
    expect(out).toContain('Peak rate');
    expect(out).toContain('Same scenario, new numbers');
  });

  it('shows a preview without an average and tags only answered self-checks', () => {
    const summary = {
      ...SAMPLE_SUMMARY,
      score: null,
      rows: [{ ...must(SAMPLE_SUMMARY.rows[0]), skipped: true, selfCheck: true, score: null, points: 0 }],
    };
    const out = text(
      render(
        <RoundSummary
          round={SAMPLE_ROUND}
          summary={summary}
          busy={false}
          takeFocus={false}
          onAgain={noop}
          onMixed={noop}
        />,
      ),
    );
    expect(out).toContain('— avg');
    expect(out).toContain('Previewed. Play it for real when ready.');
    expect(out).toContain('skip');
    expect(out).not.toContain('self-check');
  });
});

describe('NapkinRail', () => {
  const progress: NapkinProgress = {
    xp: 120,
    answered: 14,
    accuracy: 61,
    highestTier: 2,
    ladder: [
      { n: 1, name: 'Units', description: 'Base-N lengths', average: 82, answers: 5, open: true },
      { n: 2, name: 'Rates', description: 'Users to requests/s', average: null, answers: 0, open: true },
      { n: 3, name: 'Latency', description: 'Hop costs', average: null, answers: 0, open: false },
      { n: 4, name: 'Limits', description: 'Does one box hold it?', average: null, answers: 0, open: false },
      { n: 5, name: 'Scenarios', description: 'Interview prompts', average: null, answers: 0, open: false },
    ],
    weakest: [{ skill: 'nic', name: 'Bandwidth ↔ throughput', tier: 1, icon: 'wire', score: 40, answers: 3 }],
  };

  it('draws the ladder, scenarios, weakest skills and the collapsed sheet', () => {
    const html = render(
      <NapkinRail
        progress={progress}
        progressError={null}
        sheet={null}
        sheetError={null}
        busy={false}
        onStart={noop}
        onSheetToggle={noop}
      />,
    );
    const out = text(html);
    expect(html).toContain('aria-label="Drill tier 1 Units"');
    expect(html).toContain('aria-label="Tier 3 Latency, locked"');
    expect(out).toContain('locked');
    expect(out).toContain('Mixed drill · weakest first');
    expect(out).toContain('Preview: open before unlock.');
    expect(html).toContain('aria-label="Start Contest leaderboard"');
    expect(html).toContain('aria-label="Practice Bandwidth ↔ throughput"');
    expect(out).toContain('40low');
    expect(out).toContain('peeking = ×0.75 pts');
    expect(html).toMatch(/<details[^>]*>/);
    expect(html).not.toMatch(/<details[^>]*open/);
  });
});
