import { useEffect, useRef, useState } from 'react';
import type { NapkinRound, NapkinTicks } from '../../lib/napkin/api';
import { parseAnswer } from '../../lib/napkin-units';
import { optionForKey } from '../../lib/napkin/play';
import { KeyPointFeedback } from './KeyPointFeedback';
import { ChoiceAnswer, NumberAnswer, Prompt, QuestionHead } from './QuestionParts';
import { RequestPath } from './RequestPath';
import { RevealPanel } from './RevealPanel';
import { DesignSketch, WrittenAnswer } from './WrittenAnswer';

/** What a step's controls send: typed text, an option, or Show answer. */
export type StepAnswer = { raw: string } | { option: number } | { skip: true };

/** What takes focus when a step, its reveal or the summary appears; null on page load. */
export type StepFocus = 'step' | 'next' | 'summary' | null;

// NapkinStep: one step of a round, its question and, once answered, its reveal. Mount it with a key per
// step so the typed answer and the picked option start empty. Keyboard: Enter checks and advances, 1–3 or
// A–C pick an option while focus is in the step (not in the rail, not in a field).
export function NapkinStep({
  round,
  index,
  last,
  openBook,
  busy,
  error,
  focus,
  onAnswer,
  onEdit,
  onSaveTicks,
  onTicks,
  onRegrade,
  onNext,
}: {
  round: NapkinRound;
  index: number;
  last: boolean;
  openBook: boolean;
  busy: boolean;
  error: string | null;
  focus: StepFocus;
  onAnswer: (answer: StepAnswer) => void;
  onEdit: () => void;
  /** Saves a design step's ticks as its self-check; resolves true once saved. */
  onSaveTicks: (ticks: NapkinTicks) => Promise<boolean>;
  /** Keeps the ticks made while Claude grades a design step. */
  onTicks: (ticks: NapkinTicks) => void;
  /** Queues Claude grading of a design step again after it failed. */
  onRegrade: () => void;
  onNext: () => void;
}) {
  const step = round.steps[index];
  const [draft, setDraft] = useState('');
  const [picked, setPicked] = useState<number | null>(null);
  const [inputError, setInputError] = useState<string | null>(null);
  const question = step?.question;
  const reveal = step?.reveal ?? null;
  const root = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!question) return;
    function onKey(event: KeyboardEvent) {
      if (!question || event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey) return;
      const target = event.target instanceof Element ? event.target : null;
      const typing = Boolean(target?.closest('input, textarea, select, [contenteditable="true"]'));
      const control = Boolean(target?.closest('button, a, summary'));
      const onOption = Boolean(target?.closest('[data-napkin-option]'));
      const inStep = Boolean(target && root.current?.contains(target));
      if (reveal) {
        if (event.key === 'Enter' && !typing && !control) {
          event.preventDefault();
          onNext();
        }
        return;
      }
      if (question.kind !== 'choice' || typing || busy || !inStep) return;
      if (event.key === 'Enter') {
        if (picked !== null && (!control || onOption)) {
          event.preventDefault();
          onAnswer({ option: picked });
        }
        return;
      }
      const option = optionForKey(event.key, question.options.length);
      if (option !== null) {
        event.preventDefault();
        setPicked(option);
      }
    }
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('keydown', onKey);
    };
  }, [question, reveal, picked, busy, onAnswer, onNext]);

  if (!question) return null;

  const check = () => {
    if (question.unit === null) return;
    const parsed = parseAnswer(draft, question.unit);
    if (!parsed.ok) {
      setInputError(parsed.error);
      return;
    }
    onAnswer({ raw: draft });
  };
  const skip = () => {
    onAnswer({ skip: true });
  };
  // A design answer as sent, or after Show answer what was typed (not stored, but still worth comparing).
  const writtenText = reveal ? (reveal.design?.text ?? draft) : draft;

  return (
    <div ref={root} className="flex flex-col gap-4">
      <QuestionHead question={question} openBook={openBook} />
      {question.design && <DesignSketch sketch={question.design.sketch} />}
      <Prompt text={question.prompt} />
      {question.path && <RequestPath visual={question.path} />}
      {(question.kind === 'number' || question.kind === 'int') && (
        <NumberAnswer
          question={question}
          reveal={reveal}
          draft={draft}
          busy={busy}
          error={inputError ?? error}
          takeFocus={focus === 'step'}
          onDraft={value => {
            setDraft(value);
            setInputError(null);
            onEdit();
          }}
          onCheck={check}
          onSkip={skip}
        />
      )}
      {question.kind === 'choice' && (
        <ChoiceAnswer
          question={question}
          reveal={reveal}
          picked={picked}
          busy={busy}
          takeFocus={focus === 'step'}
          onPick={setPicked}
          onCheck={() => {
            if (picked !== null) onAnswer({ option: picked });
          }}
          onSkip={skip}
        />
      )}
      {question.kind === 'design' && (!reveal || writtenText !== '') && (
        <WrittenAnswer
          text={writtenText}
          answered={reveal !== null}
          busy={busy}
          takeFocus={focus === 'step'}
          onText={value => {
            setDraft(value);
            onEdit();
          }}
          onDone={() => {
            onAnswer({ raw: draft });
          }}
          onSkip={skip}
        />
      )}
      {error && question.kind !== 'number' && question.kind !== 'int' && (
        <p role="alert" className="m-0 font-mono text-[12.5px] text-accent">
          {error}
        </p>
      )}
      {reveal?.design && (
        <KeyPointFeedback
          design={reveal.design}
          score={reveal.score}
          points={reveal.points}
          last={last}
          busy={busy}
          takeFocus={focus === 'next'}
          onSave={onSaveTicks}
          onTicks={onTicks}
          onRegrade={onRegrade}
          onNext={onNext}
        />
      )}
      {reveal && !reveal.design && (
        <RevealPanel question={question} reveal={reveal} last={last} takeFocus={focus === 'next'} onNext={onNext} />
      )}
    </div>
  );
}
