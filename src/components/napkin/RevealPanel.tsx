import { useEffect, useRef, type ReactNode } from 'react';
import { buttonClassName } from '../ui';
import type { NapkinQuestion, NapkinReveal } from '../../lib/napkin/api';
import { cn } from '../../lib/utils';
import { Emphasis } from './Emphasis';
import { RevealVisuals } from './RevealVisuals';
import { Chip } from './QuestionParts';

// What the reveal says the answer was, for a skipped step and for a whole-number comparison.
function answerText(question: NapkinQuestion, reveal: NapkinReveal): string {
  const n = reveal.number;
  if (question.kind === 'choice') return 'see the marked option';
  if (!n) return 'see below';
  if (question.kind === 'int')
    return n.exact || n.accepted.lo === n.accepted.hi
      ? n.truthText
      : `${n.truthText} (accepted ${String(n.accepted.lo)}–${String(n.accepted.hi)})`;
  return `≈ ${n.truthText}`;
}

function VerdictRow({ question, reveal }: { question: NapkinQuestion; reveal: NapkinReveal }) {
  if (reveal.skipped || reveal.score === null) {
    return (
      <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
        {question.kind !== 'design' && (
          <span className="text-[17px] font-medium">Answer: {answerText(question, reveal)}</span>
        )}
        <span className="font-mono text-[13px] text-ink-60">
          {reveal.skipped ? 'skipped · not scored' : 'saved · not scored yet'}
        </span>
      </div>
    );
  }
  const n = reveal.number;
  let comparison: ReactNode = null;
  if (n?.valueText) comparison = `you ${n.valueText} · answer ${answerText(question, reveal)} · `;
  return (
    <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
      <span className="font-mono text-[40px] leading-none tabular-nums">
        {reveal.score}
        <small className="text-sm text-ink-60">/100</small>
      </span>
      {reveal.verdict && (
        <span className={cn('text-[17px] font-medium', reveal.verdict.bad && 'text-accent')}>
          {reveal.verdict.text}
        </span>
      )}
      <span className="font-mono text-[13px] text-ink-60">
        {comparison}+{reveal.points} XP
      </span>
      {reveal.openBook && <Chip warn>open book ×0.75</Chip>}
    </div>
  );
}

// RevealPanel: the score and verdict, the visuals, the worked lines in the handwritten font, the numbers
// to know, and Next (Finish on the last step). takeFocus moves focus to Next, so Enter advances. Without
// onNext (a history replay) there is no Next.
export function RevealPanel({
  question,
  reveal,
  last = false,
  takeFocus = false,
  onNext,
}: {
  question: NapkinQuestion;
  reveal: NapkinReveal;
  last?: boolean;
  takeFocus?: boolean;
  onNext?: () => void;
}) {
  const next = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (takeFocus) next.current?.focus({ preventScroll: true });
  }, [takeFocus]);
  return (
    <section aria-label="Answer" className="grid gap-3.5 border-t border-ink-30 pt-4">
      <VerdictRow question={question} reveal={reveal} />
      <RevealVisuals visuals={reveal.visuals} />
      {reveal.solution.length > 0 && (
        <ul className="m-0 grid list-none gap-0.5 overflow-x-auto border-l-2 border-accent py-0 pr-0 pl-4 font-hand text-[16px] leading-[1.55] md:text-[17px]">
          {reveal.solution.map((line, i) => (
            <li key={i}>
              <Emphasis text={line} strongClassName="font-hand font-normal" />
            </li>
          ))}
        </ul>
      )}
      {reveal.know.length > 0 && (
        <ul aria-label="Numbers to know" className="m-0 flex list-none flex-wrap gap-1.5 p-0">
          {reveal.know.map(line => (
            <li key={line} className="border border-ink-30 px-2 py-[3px] text-[13px]">
              <span className="font-mono text-[10px] tracking-[0.1em] text-ink-60">KNOW · </span>
              {line}
            </li>
          ))}
        </ul>
      )}
      {onNext && (
        <div className="flex justify-end">
          <button ref={next} type="button" className={buttonClassName({ variant: 'primary' })} onClick={onNext}>
            {last ? 'Finish' : 'Next'}
          </button>
        </div>
      )}
    </section>
  );
}
