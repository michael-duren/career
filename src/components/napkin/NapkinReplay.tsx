import { Label } from '../ui';
import type { NapkinReveal, NapkinRound, NapkinStep } from '../../lib/napkin/api';
import { designStatusText, roundWhen } from '../../lib/napkin/history';
import { DesignSketch } from './DesignStepSeam';
import { ChoiceAnswer, Chip, Prompt, QuestionHead, ScenarioFacts } from './QuestionParts';
import { RequestPath } from './RequestPath';
import { RevealPanel } from './RevealPanel';
import { RoundSummary } from './RoundSummary';

// NapkinReplay: a finished round from /napkin/history, replayed as the play page drew it: the summary,
// then every step with its question and reveal, all read-only. A design step shows what the API holds
// for it today: the written answer, its status and self-check score, and the model answer.

const noop = () => undefined;

type DesignAnswer = NonNullable<NapkinReveal['design']>;

function DesignReplay({ reveal, design }: { reveal: NapkinReveal; design: DesignAnswer }) {
  return (
    <section aria-label="Design answer" className="grid gap-3.5 border-t border-ink-30 pt-4">
      <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
        {reveal.score !== null && !reveal.skipped && (
          <span className="font-mono text-[40px] leading-none tabular-nums">
            {reveal.score}
            <small className="text-sm text-ink-60">/100</small>
          </span>
        )}
        <Chip>{designStatusText(reveal, design)}</Chip>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label as="p" className="m-0">
          Your answer
        </Label>
        {design.text ? (
          <p className="m-0 max-w-[68ch] text-[15px] leading-[1.5] whitespace-pre-wrap">{design.text}</p>
        ) : (
          <p className="m-0 text-[13.5px] text-ink-60">Not written: the answer was shown.</p>
        )}
      </div>
      <div className="flex flex-col gap-1.5">
        <Label as="p" className="m-0">
          Model answer
        </Label>
        <p className="m-0 max-w-[68ch] text-[15px] leading-[1.5]">{design.model}</p>
        {design.followUp && <p className="ui-note m-0 max-w-[60ch] !text-[16px]">{design.followUp}</p>}
      </div>
    </section>
  );
}

/** ReplayStep: one answered step, its question and reveal, without controls. */
export function ReplayStep({ step, stepCount }: { step: NapkinStep; stepCount: number }) {
  const { question, reveal } = step;
  if (!reveal) return null;
  const n = question.index + 1;
  return (
    <section
      aria-label={`Step ${String(n)}`}
      className="flex min-w-0 flex-col gap-4 border-t border-ink-30 pt-5 first:border-t-0 first:pt-0"
    >
      <Label as="p" className="m-0">
        Step {n}/{stepCount}
      </Label>
      <QuestionHead question={question} openBook={reveal.openBook} />
      {question.design && <DesignSketch sketch={question.design.sketch} />}
      <Prompt text={question.prompt} />
      {question.path && <RequestPath visual={question.path} />}
      {question.kind === 'choice' && (
        <ChoiceAnswer
          question={question}
          reveal={reveal}
          picked={null}
          busy={false}
          takeFocus={false}
          onPick={noop}
          onCheck={noop}
          onSkip={noop}
        />
      )}
      {reveal.design ? (
        <DesignReplay reveal={reveal} design={reveal.design} />
      ) : (
        <RevealPanel question={question} reveal={reveal} />
      )}
    </section>
  );
}

/** NapkinReplay: the round's date, scenario facts and summary, then each step. */
export function NapkinReplay({ round }: { round: NapkinRound }) {
  return (
    <div className="flex flex-col gap-5">
      <Label as="p" className="m-0">
        {roundWhen(round.finishedAt ?? round.startedAt)}
      </Label>
      {round.summary && <RoundSummary round={round} summary={round.summary} />}
      <ScenarioFacts round={round} />
      <div className="flex flex-col gap-6">
        {round.steps.map(step => (
          <ReplayStep key={step.question.index} step={step} stepCount={round.stepCount} />
        ))}
      </div>
    </div>
  );
}
