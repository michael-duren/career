import { useEffect, useId, useRef, type ReactNode } from 'react';
import { Box, Button, Label } from '../ui';
import { CheckIcon } from '../ui/icons';
import type { NapkinQuestion, NapkinReveal, NapkinRound } from '../../lib/napkin/api';
import { placeholderFor, previewAnswer, unitHint } from '../../lib/napkin/play';
import { cn } from '../../lib/utils';
import { Emphasis } from './Emphasis';
import { NapkinIcon } from './NapkinIcon';

// The parts of a question as the play page draws it (docs/napkin/spec.md, "Core loop" and "Visuals"):
// the kind-of-answer head, the scenario facts, the prompt, and the number field or the options.

/** A small bordered mono tag; warn draws it in the accent (its words carry the meaning too). */
export function Chip({ children, warn = false }: { children: ReactNode; warn?: boolean }) {
  return (
    <span
      className={cn(
        'border px-[7px] py-0.5 font-mono text-[10.5px] tracking-[0.08em] uppercase',
        warn ? 'border-accent text-accent' : 'border-ink-30 text-ink-60',
      )}
    >
      {children}
    </span>
  );
}

// QuestionHead: a 56px Box with the skill's icon, the kind of answer in mono, and the skill and tier chips.
export function QuestionHead({ question, openBook }: { question: NapkinQuestion; openBook: boolean }) {
  return (
    <div className="flex items-center gap-3.5">
      <Box className="grid size-14 flex-none place-items-center">
        <NapkinIcon name={question.icon} size={30} />
      </Box>
      <div className="flex min-w-0 flex-col gap-1.5">
        <p className="m-0 font-mono text-[12px] tracking-[0.12em] uppercase">{question.answerKind}</p>
        <div className="flex flex-wrap gap-1.5">
          <Chip>{question.skillName}</Chip>
          <Chip>Tier {question.tier}</Chip>
          {question.design && <Chip>{question.design.chip}</Chip>}
          {openBook && question.kind !== 'design' && <Chip warn>Open book ×0.75</Chip>}
        </div>
      </div>
    </div>
  );
}

// Prompt: the question text, with the engine's **…** in mono.
export function Prompt({ text }: { text: string }) {
  return (
    <p className="m-0 max-w-[62ch] text-[17px] leading-[1.45] text-pretty md:text-[19px]">
      <Emphasis text={text} strongClassName="text-[0.92em]" />
    </p>
  );
}

// ScenarioFacts: a scenario's name, subtitle and facts table in a dashed frame; a compact list on phones.
export function ScenarioFacts({ round }: { round: NapkinRound }) {
  if (!round.scenario) return null;
  return (
    <section aria-label="Scenario facts" className="border border-dashed border-ink-30 px-3.5 py-3">
      <p className="m-0 text-[17px] font-medium">{round.scenario.name}</p>
      <p className="m-0 mb-2.5 text-sm text-ink-60">{round.scenario.sub}</p>
      <dl className="m-0 grid gap-x-[18px] gap-y-1.5 sm:grid-cols-[repeat(auto-fill,minmax(170px,1fr))]">
        {round.facts.map(fact => (
          <div
            key={fact.label}
            className="flex justify-between gap-3 border-b border-ink-14 py-1.5 sm:flex-col sm:justify-start sm:gap-0.5 sm:border-0 sm:py-0"
          >
            <dt className="flex items-center gap-1.5 font-mono text-[10.5px] tracking-[0.1em] text-ink-60 uppercase">
              <NapkinIcon name={fact.icon} size={14} className="flex-none max-sm:hidden" />
              {fact.label}
            </dt>
            <dd className="m-0 text-right font-mono text-sm tabular-nums sm:text-left">{fact.value}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

// NumberAnswer: the answer field with the live "= 1.2k/s" preview, Check and Show answer. After the
// answer it stays, disabled, with what was typed.
export function NumberAnswer({
  question,
  reveal,
  draft,
  busy,
  error,
  takeFocus,
  onDraft,
  onCheck,
  onSkip,
}: {
  question: NapkinQuestion;
  reveal: NapkinReveal | null;
  draft: string;
  busy: boolean;
  error: string | null;
  takeFocus: boolean;
  onDraft: (value: string) => void;
  onCheck: () => void;
  onSkip: () => void;
}) {
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const answered = reveal !== null;
  const preview = answered ? null : previewAnswer(draft, question);
  const message = error ?? (preview && !preview.ok ? preview.text : null);
  useEffect(() => {
    if (takeFocus) input.current?.focus({ preventScroll: true });
  }, [takeFocus]);
  return (
    <div className="flex flex-col gap-1">
      <form
        className="flex flex-wrap items-stretch gap-2.5"
        autoComplete="off"
        noValidate
        onSubmit={event => {
          event.preventDefault();
          if (!answered && !busy) onCheck();
        }}
      >
        <input
          ref={input}
          id={`${id}-answer`}
          inputMode="text"
          spellCheck={false}
          aria-label="Your answer"
          aria-describedby={`${id}-hint ${id}-preview`}
          aria-invalid={message ? true : undefined}
          placeholder={placeholderFor(question)}
          value={answered ? (reveal.number?.raw ?? draft) : draft}
          disabled={answered}
          onChange={event => {
            onDraft(event.target.value);
          }}
          className="h-11 min-w-0 flex-[1_1_220px] rounded-none border border-ink-30 bg-transparent px-3 font-mono text-[18px] text-ink placeholder:text-ink-60 focus:border-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink disabled:text-ink-60"
        />
        {!answered && (
          <>
            <Button type="submit" variant="primary" disabled={busy}>
              Check
            </Button>
            <Button disabled={busy} onClick={onSkip}>
              Show answer
            </Button>
          </>
        )}
      </form>
      <p id={`${id}-hint`} className="m-0 font-mono text-[12px] text-ink-60">
        {unitHint(question)}
      </p>
      <p
        id={`${id}-preview`}
        aria-live="polite"
        className={cn('m-0 min-h-[1.4em] font-mono text-[12.5px]', message ? 'text-accent' : 'text-ink-60')}
      >
        {message ?? (preview?.ok ? preview.text : '')}
      </p>
    </div>
  );
}

const KEYS = ['A', 'B', 'C'];

// ChoiceAnswer: three option buttons (1–3 or A–C pick one, Enter checks), then Check and Show answer. Once answered,
// the correct option gets a solid ink border and a check; a wrong pick an accent border and a strike.
export function ChoiceAnswer({
  question,
  reveal,
  picked,
  busy,
  takeFocus,
  onPick,
  onCheck,
  onSkip,
}: {
  question: NapkinQuestion;
  reveal: NapkinReveal | null;
  picked: number | null;
  busy: boolean;
  /** Focus the first option, as when Next lands on this step. */
  takeFocus: boolean;
  onPick: (option: number) => void;
  onCheck: () => void;
  onSkip: () => void;
}) {
  const answered = reveal !== null;
  const shownPick = answered ? (reveal.choice?.picked ?? null) : picked;
  const first = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (takeFocus) first.current?.focus({ preventScroll: true });
  }, [takeFocus]);
  return (
    <div className="flex flex-col gap-3.5">
      <div role="group" aria-label="Options" className="grid gap-2">
        {question.options.map((label, i) => {
          const revealed = reveal?.choice?.options[i];
          const correct = revealed?.correct === true;
          const wrongPick = answered && !correct && shownPick === i;
          const showNote = revealed && (correct || shownPick === i);
          return (
            <button
              key={label}
              ref={i === 0 ? first : undefined}
              type="button"
              data-napkin-option=""
              aria-pressed={shownPick === i}
              disabled={answered || busy}
              onClick={() => {
                onPick(i);
              }}
              className={cn(
                'flex min-h-11 items-baseline gap-3 border bg-transparent px-3.5 py-2.5 text-left text-[15px] text-ink',
                'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink',
                !answered && 'cursor-pointer hover:border-ink',
                !answered && (shownPick === i ? 'border-ink bg-ink-05' : 'border-ink-30'),
                answered && (correct ? 'border-ink' : wrongPick ? 'border-accent' : 'border-ink-14'),
              )}
            >
              <span className="flex-none font-mono text-[11px] text-ink-60">{KEYS[i]}</span>
              <span className="min-w-0 flex-1">
                <span className={cn(wrongPick && 'line-through')}>
                  <Emphasis text={label} />
                </span>
                {showNote && (
                  <span className="mt-1 block text-[13px] text-ink-60">
                    <Emphasis text={revealed.note} />
                  </span>
                )}
              </span>
              {correct && (
                <span className="flex flex-none items-center gap-1 self-center font-mono text-[10.5px] tracking-[0.08em] uppercase">
                  <CheckIcon size={16} />
                  correct
                </span>
              )}
              {wrongPick && (
                <span className="flex-none self-center font-mono text-[10.5px] tracking-[0.08em] text-accent uppercase">
                  your pick
                </span>
              )}
            </button>
          );
        })}
      </div>
      {!answered && (
        <div className="flex flex-wrap gap-2.5">
          <Button variant="primary" disabled={picked === null || busy} onClick={onCheck}>
            Check
          </Button>
          <Button disabled={busy} onClick={onSkip}>
            Show answer
          </Button>
        </div>
      )}
      {!answered && (
        <Label as="p" className="m-0 max-md:hidden">
          Keys 1–3 or A–C pick · Enter checks
        </Label>
      )}
    </div>
  );
}
