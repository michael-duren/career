import type { ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { NapkinDesignReveal, NapkinProgress, NapkinQuestion, NapkinReveal } from '../../lib/napkin/api';
import {
  SAMPLE_ANSWER,
  SAMPLE_DESIGN_QUESTION,
  SAMPLE_DESIGN_REVEAL,
  SAMPLE_DESIGN_ROUND,
  SAMPLE_PATH_QUESTION,
  SAMPLE_QUESTION,
  SAMPLE_ROUND,
  SAMPLE_SUMMARY,
  SAMPLE_VISUAL_ROUND,
} from '../../lib/napkin/samples';
import { Emphasis } from './Emphasis';
import { KeyPointFeedback } from './KeyPointFeedback';
import { NapkinRail } from './NapkinRail';
import { NapkinStep } from './NapkinStep';
import { ChoiceAnswer, QuestionHead, ScenarioFacts } from './QuestionParts';
import { RevealPanel } from './RevealPanel';
import { RoundSummary } from './RoundSummary';
import { WrittenAnswer } from './WrittenAnswer';

const render = (node: ReactNode) => renderToStaticMarkup(node);
const text = (html: string) => html.replace(/<[^>]+>/g, '');
const noop = () => undefined;
const saveNoop = () => Promise.resolve(false);
function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('sample value missing');
  return value;
}
function selfCheck(reveal: NapkinReveal): Extract<NapkinDesignReveal, { status: 'self' }> {
  if (reveal.design?.status !== 'self') throw new Error('the sample is not a self-check');
  return reveal.design;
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
        onSaveTicks={saveNoop}
        onTicks={noop}
        onRegrade={noop}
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
      rows: [
        { ...must(SAMPLE_SUMMARY.rows[0]), skipped: true, score: null, points: 0 },
        {
          ...must(SAMPLE_SUMMARY.rows[0]),
          index: 1,
          skill: 'design',
          skillName: 'Design question',
          skipped: true,
          score: null,
          points: 0,
        },
      ],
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

  it('shows a saved self-check in its own stat, apart from the average, and tags its row', () => {
    const summary = {
      ...SAMPLE_SUMMARY,
      selfCheck: 35,
      rows: [
        ...SAMPLE_SUMMARY.rows,
        {
          index: 1,
          skill: 'design',
          skillName: 'Design question',
          score: 35,
          points: 0,
          openBook: false,
          skipped: false,
          selfCheck: true,
          pending: false,
        },
      ],
    };
    const html = render(
      <RoundSummary
        round={SAMPLE_ROUND}
        summary={summary}
        busy={false}
        takeFocus={false}
        onAgain={noop}
        onMixed={noop}
      />,
    );
    const out = text(html);
    expect(out).toContain('86 avg');
    expect(out).toContain('Design · self-check35');
    expect(out).toContain('Design questionself-check');
    // A self-check score under 70 is not drawn as a miss.
    expect(html).not.toContain('text-accent');
  });
});

describe('the design step', () => {
  const design = selfCheck(SAMPLE_DESIGN_REVEAL);
  const step = (reveal: NapkinReveal | null) =>
    render(
      <NapkinStep
        round={{
          ...SAMPLE_DESIGN_ROUND,
          steps: [must(SAMPLE_DESIGN_ROUND.steps[0]), { question: SAMPLE_DESIGN_QUESTION, reveal }],
        }}
        index={1}
        last
        openBook={false}
        busy={false}
        error={null}
        focus={null}
        onAnswer={noop}
        onEdit={noop}
        onSaveTicks={saveNoop}
        onTicks={noop}
        onRegrade={noop}
        onNext={noop}
      />,
    );

  it('draws the capacity sketch above the prompt, then the text area and its tools', () => {
    const html = step(null);
    expect(html.indexOf('aria-label="Your capacity sketch"')).toBeGreaterThan(-1);
    expect(html.indexOf('aria-label="Your capacity sketch"')).toBeLessThan(
      html.indexOf('Non-functional requirements: redirects'),
    );
    expect(html).toMatch(/<textarea[^>]*rows="8"[^>]*maxLength="3000"[^>]*aria-label="Your answer"/);
    expect(html).toContain(
      'placeholder="Talk it through like the interview: which way you scale, the numbers that say so, what you&#x27;d watch."',
    );
    expect(text(html)).toContain('0 / 3000');
    expect(text(html)).toContain('Start 3:00 timer');
    expect(text(html)).toContain('Done');
    expect(text(html)).toContain('Show answer');
    expect(html).not.toContain('aria-label="Answer"');
  });

  it('keeps Dictate disabled with a dashed border until dictation is set up', () => {
    const html = render(
      <WrittenAnswer
        text=""
        answered={false}
        busy={false}
        takeFocus={false}
        onText={noop}
        onDone={noop}
        onSkip={noop}
      />,
    );
    expect(html).toContain(
      '<button type="button" disabled="" title="Dictation needs transcription set up" class="ui-btn border-dashed">',
    );
    expect(text(html)).toContain('Dictate');
  });

  it('counts characters as you type', () => {
    const html = render(
      <WrittenAnswer
        text="Scale reads."
        answered={false}
        busy={false}
        takeFocus={false}
        onText={noop}
        onDone={noop}
        onSkip={noop}
      />,
    );
    expect(text(html)).toContain('12 / 3000');
  });

  it('keeps the answer read-only after Done, with the self-check under it', () => {
    const html = step(SAMPLE_DESIGN_REVEAL);
    expect(html).toMatch(/<textarea[^>]*readOnly=""/);
    expect(text(html)).toContain(must(design.text));
    expect(text(html)).not.toContain('Start 3:00 timer');
    expect(text(html)).not.toContain('Show answer');
    expect(html).toContain('aria-label="Answer"');
    expect(text(html)).toContain('Tick what you covered');
  });

  it('hides the empty text area after Show answer and shows the rubric read-only', () => {
    const skipped: NapkinReveal = {
      ...SAMPLE_DESIGN_REVEAL,
      skipped: true,
      design: {
        ...design,
        status: 'shown',
        text: null,
        ticks: { points: [], flags: [] },
        saved: false,
        selfScore: null,
        reason: null,
      },
    };
    const html = step(skipped);
    expect(html).not.toContain('<textarea');
    const out = text(html);
    expect(out).toContain('Key points and a model answer');
    expect(out).toContain('skipped · not scored');
    expect(out).not.toContain('/100');
    expect(out).not.toContain('Save self-check');
    expect(out).toContain(design.model.slice(0, 60));
    expect(html.match(/type="checkbox"/g)).toHaveLength(10);
    expect(html.match(/type="checkbox" class="ui-check__input" disabled=""/g)).toHaveLength(10);
    expect(out).toContain('Finish');
  });
});

describe('KeyPointFeedback', () => {
  const design = selfCheck(SAMPLE_DESIGN_REVEAL);
  const feedback = (props: Partial<Parameters<typeof KeyPointFeedback>[0]> = {}) =>
    render(
      <KeyPointFeedback
        design={design}
        score={null}
        points={0}
        last
        busy={false}
        takeFocus={false}
        onSave={saveNoop}
        onTicks={noop}
        onRegrade={noop}
        onNext={noop}
        {...props}
      />,
    );

  it('scores the ticks live: ticked weights minus 10 per red flag', () => {
    const html = feedback();
    const out = text(html);
    expect(out).toContain('AI grading is off · check yourself');
    expect(out).toContain('35/100');
    expect(out).toContain('Tick what you covered');
    expect(out).toContain('self-graded · not counted toward XP or unlocks');
    expect(html.match(/type="checkbox"/g)).toHaveLength(10);
    expect(html.match(/checked=""/g)).toHaveLength(3);
    expect(html).not.toContain('disabled=""');
  });

  it('lists each key point with its concept and weight, and each red flag at −10', () => {
    const out = text(feedback());
    expect(out).toContain('Key points · did you say this?');
    expect(out).toContain('Read-heavy (100:1): scale the read path with cache and read replicas');
    expect(out).toContain('read scaling25');
    expect(out).toContain('Red flags · did you say this?');
    expect(out).toContain('Puts a queue in front of the writes−10');
    expect(out.match(/−10/g)).toHaveLength(4);
  });

  it('shows the model answer and the follow-up as a handwritten note', () => {
    const html = feedback();
    expect(text(html)).toContain('Model answer');
    expect(text(html)).toContain(design.model.slice(0, 60));
    expect(text(html)).toContain('Interviewer follows up');
    expect(html).toContain(`<p class="ui-note m-0 !text-[18px] leading-[1.35]">${design.followUp}</p>`);
    expect(text(html)).toContain('Save self-check');
    expect(text(html)).toContain('Finish');
  });

  it('locks the ticks once saved and shows the saved score', () => {
    const html = feedback({ design: { ...design, saved: true, selfScore: 35 }, last: false });
    const out = text(html);
    expect(out).toContain('35/100');
    expect(out).toContain('Self-check saved');
    expect(out).not.toContain('Save self-check');
    expect(out).toContain('Next');
    expect(html.match(/type="checkbox" class="ui-check__input" disabled=""/g)).toHaveLength(10);
  });

  it('floors the score at 0', () => {
    const out = text(
      feedback({ design: { ...design, ticks: { points: [], flags: ['shards_writes', 'write_queue'] } } }),
    );
    expect(out).toContain('0/100');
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
    concepts: [],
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
