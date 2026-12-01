import type { ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { NapkinDesignReveal, NapkinSettings } from '../../lib/napkin/api';
import {
  SAMPLE_FAILED_DESIGN,
  SAMPLE_GRADE,
  SAMPLE_GRADED_REVEAL,
  SAMPLE_PENDING_DESIGN,
  SAMPLE_ROUND,
  SAMPLE_SUMMARY,
} from '../../lib/napkin/samples';
import { KeyPointFeedback } from './KeyPointFeedback';
import { GradingPanel, NapkinSettings as SettingsPanel } from './NapkinSettings';
import { RoundSummary } from './RoundSummary';

// Claude grading's states (docs/napkin/spec.md, "Claude grading"): the wait, the AI reveal, a failure, the
// settings panel and a summary row still being graded, rendered from the sample reveals.

const render = (node: ReactNode) => renderToStaticMarkup(node);
const text = (html: string) => html.replace(/<[^>]+>/g, '');
const noop = () => undefined;

function graded(): Extract<NapkinDesignReveal, { status: 'graded' }> {
  const design = SAMPLE_GRADED_REVEAL.design;
  if (design?.status !== 'graded') throw new Error('the sample is not graded');
  return design;
}

const feedback = (design: NapkinDesignReveal, score: number | null = null, points = 0) =>
  render(
    <KeyPointFeedback
      design={design}
      score={score}
      points={points}
      last={false}
      busy={false}
      takeFocus={false}
      onSave={() => Promise.resolve(false)}
      onTicks={noop}
      onRegrade={noop}
      onNext={noop}
    />,
  );

describe('KeyPointFeedback while Claude grades', () => {
  it('says Grading… and offers the key points to tick, with the model answer hidden', () => {
    const html = feedback(SAMPLE_PENDING_DESIGN);
    const out = text(html);
    expect(out).toContain('Grading…');
    expect(out).toContain('tick what you think you covered');
    expect(out).toContain('Key points · did you say this?');
    expect(html.match(/type="checkbox"/g)).toHaveLength(10);
    expect(html).not.toContain('disabled=""');
    expect(html.match(/checked=""/g)).toHaveLength(2);
    expect(out).not.toContain('Model answer');
    expect(out).not.toContain('Interviewer follows up');
    expect(out).not.toContain('/100');
    expect(out).not.toContain('Save self-check');
    expect(out).toContain('Next');
  });

  it('says why grading waits when something holds it', () => {
    const out = text(feedback({ ...SAMPLE_PENDING_DESIGN, hold: 'limit' }));
    expect(out).toContain('AI grading limit is used up. Grading picks up again tomorrow.');
  });
});

describe('KeyPointFeedback once Claude graded', () => {
  const design = graded();

  it('shows the score, "Graded by Claude", the XP and the comparison with your ticks', () => {
    const out = text(feedback(design, 35, 11));
    expect(out).toContain('35/100');
    expect(out).toContain('Graded by Claude');
    expect(out).toContain('+11 XP');
    expect(out).toContain('You ticked 3 · Claude found 3');
  });

  it('marks each key point with the evidence quote and your tick', () => {
    const html = feedback(design, 35, 11);
    const out = text(html);
    expect(out).toContain('Key points · graded by Claude');
    expect(html).not.toContain('type="checkbox"');
    expect(out).toContain('I scale the read path: a cache in each region and read replicas');
    expect(out.match(/you ticked/g)).toHaveLength(3);
    expect(out.match(/not ticked/g)).toHaveLength(3);
    // A hit is an X, a partial half hatched, a miss empty; the word says the same.
    expect(html.match(/<path d="M3 3 L13 13 M13 3 L3 13"/g)).toHaveLength(1);
    expect(html.match(/ui-hatch--diagonal absolute/g)).toHaveLength(2);
    expect(out.match(/miss/g)).toHaveLength(3);
  });

  it('lists the red flags found, number checks, strengths and gaps, then the model answer and follow-up', () => {
    const out = text(feedback(design, 35, 11));
    expect(out).toContain('Red flags found');
    expect(out).toContain('Puts a queue in front of the writes');
    expect(out).toContain('I would still put a queue in front of them');
    expect(out).toContain('Number checks');
    expect(out).toContain('Peak writes · 6.94k/s');
    expect(out).toContain(SAMPLE_GRADE.strengths[0]);
    expect(out).toContain('Say next time');
    expect(out).toContain(SAMPLE_GRADE.gaps[1]);
    expect(out).toContain('Model answer');
    expect(out).toContain('Interviewer follows up');
  });

  it('leaves out the comparison when you ticked nothing', () => {
    const out = text(feedback({ ...design, ticks: { points: [], flags: [] } }, 35, 11));
    expect(out).not.toContain('You ticked');
    expect(out).not.toContain('not ticked');
  });
});

describe('KeyPointFeedback after grading failed', () => {
  it('shows the error, Re-grade, the checklist and the model answer', () => {
    const html = feedback(SAMPLE_FAILED_DESIGN);
    const out = text(html);
    expect(out).toContain('Grading failed');
    expect(out).toContain('Anthropic API returned 529 overloaded_error');
    expect(out).toContain('Re-grade');
    expect(html.match(/type="checkbox"/g)).toHaveLength(10);
    expect(out).toContain('Model answer');
  });

  it('says why Re-grade cannot run while grading is off', () => {
    const out = text(feedback({ ...SAMPLE_FAILED_DESIGN, hold: 'off' }));
    expect(out).not.toContain('Re-grade');
    expect(out).toContain('AI grading is off in the Napkin settings.');
  });
});

describe('the settings panel', () => {
  const grading: NapkinSettings['grading'] = {
    keyConfigured: true,
    enabled: true,
    model: 'claude-sonnet-5',
    dailyLimit: 50,
    usedToday: 3,
    pausedUntil: null,
    pauseReason: null,
    fallback: null,
  };
  const panel = (g: NapkinSettings['grading']) => render(<GradingPanel grading={g} saving={false} onToggle={noop} />);

  it('starts collapsed', () => {
    const out = text(render(<SettingsPanel />));
    expect(out).toContain('Settings');
    expect(out).toContain('AI grading');
  });

  it('shows the switch, the model and today’s count', () => {
    const html = panel(grading);
    expect(html).toContain('role="switch" aria-checked="true"');
    expect(html).not.toContain('disabled=""');
    const out = text(html);
    expect(out).toContain('claude-sonnet-5');
    expect(out).toContain('3 / 50 requests');
  });

  it('locks the switch without a key, and says so', () => {
    const html = panel({ ...grading, keyConfigured: false, fallback: 'no_key' });
    expect(html).toContain('role="switch" aria-checked="false" disabled=""');
    expect(text(html)).toContain('Needs ANTHROPIC_API_KEY on the server.');
  });

  it('says when the limit is used up or grading is paused', () => {
    const out = text(
      panel({
        ...grading,
        usedToday: 50,
        fallback: 'limit',
        pausedUntil: '2026-11-30T15:15:00Z',
        pauseReason: 'Anthropic API returned 401 authentication_error: check ANTHROPIC_API_KEY',
      }),
    );
    expect(out).toContain('new design answers are self-checked until tomorrow');
    expect(out).toMatch(/Paused until \d{1,2}:\d{2} [AP]M · Anthropic API returned 401/);
  });
});

describe('RoundSummary while a grade is pending', () => {
  it('reads "grading…" in the design row until its score lands', () => {
    const summary = {
      ...SAMPLE_SUMMARY,
      rows: [
        ...SAMPLE_SUMMARY.rows,
        {
          index: 1,
          skill: 'design',
          skillName: 'Design question',
          score: null,
          points: 0,
          openBook: false,
          skipped: false,
          selfCheck: false,
          pending: true,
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
    expect(out).toContain('Design questiongrading…');
    expect(out).not.toContain('self-check');
  });
});
