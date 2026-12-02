import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Button, Checkbox, Label, buttonClassName } from '../ui';
import type { NapkinDesignReveal, NapkinGrade, NapkinTicks } from '../../lib/napkin/api';
import {
  RED_FLAG_PENALTY,
  fallbackText,
  holdText,
  selfCheckScore,
  tickComparison,
  toggleTick,
} from '../../lib/napkin/play';
import { cn } from '../../lib/utils';
import { Chip } from './QuestionParts';

// KeyPointFeedback: the answered design step (docs/napkin/spec.md, "Claude grading" and "Self-check"), one
// view per status:
// - shown: after Show answer, the rubric read-only and unscored.
// - self: the self-check, with why Claude did not grade it: a live score, the key points and red flags as
//   checkboxes, Save self-check.
// - pending: "Grading…" while Claude grades; the key points are an optional checklist to tick meanwhile
//   (saved as you tick), and the model answer stays hidden so it cannot steer the ticks.
// - graded: Claude's score and marks with their evidence quotes, your ticks beside them, red flags, number
//   checks, strengths and gaps.
// - failed: why grading gave up, Re-grade, and the checklist.
// Every view ends with the model answer (except while pending), the follow-up as a handwritten accent note,
// and Next. Without onNext (a history replay) it is read-only, with no buttons.

const conceptLabel = (concept: string) => concept.replaceAll('_', ' ');

function TickRow({
  checked,
  locked,
  onChange,
  children,
  aside,
}: {
  checked: boolean;
  locked: boolean;
  onChange: (on: boolean) => void;
  children: ReactNode;
  aside: ReactNode;
}) {
  return (
    <li className="border-b border-ink-14">
      <label className="grid cursor-pointer grid-cols-[22px_minmax(0,1fr)_auto] items-start gap-2.5 py-2.5 text-[14.5px] has-[:disabled]:cursor-default">
        <Checkbox
          checked={checked}
          disabled={locked}
          onChange={event => {
            onChange(event.target.checked);
          }}
          className="mt-0.5"
        />
        <span className="min-w-0">{children}</span>
        <span className="flex items-center gap-2">{aside}</span>
      </label>
    </li>
  );
}

type Mark = NapkinGrade['points'][number]['mark'];

const MARK_LABEL: Record<Mark, string> = { hit: 'hit', partial: 'partial', miss: 'miss' };

// MarkBox: the grader's mark on a key point, drawn like the checkbox: an X for a hit, the box half hatched
// for a partial, empty for a miss. The word beside it says the same, so the mark is never shape-only.
function MarkBox({ mark }: { mark: Mark }) {
  return (
    <span aria-hidden="true" className="relative mt-0.5 inline-block size-4 overflow-hidden border border-ink">
      {mark === 'partial' && <span className="ui-hatch--diagonal absolute inset-y-0 left-0 w-1/2" />}
      {mark === 'hit' && (
        <svg viewBox="0 0 16 16" className="absolute inset-0 size-full" fill="none" stroke="currentColor">
          <path d="M3 3 L13 13 M13 3 L3 13" strokeWidth="1" />
        </svg>
      )}
    </span>
  );
}

function Quote({ children, accent = false }: { children: string; accent?: boolean }) {
  return (
    <q className={cn('mt-1 block font-hand text-[16px] leading-[1.35]', accent ? 'text-accent' : 'text-ink-60')}>
      {children}
    </q>
  );
}

function Weight({ children, accent = false }: { children: ReactNode; accent?: boolean }) {
  return (
    <span className={cn('min-w-7 text-right font-mono text-[13px] font-medium tabular-nums', accent && 'text-accent')}>
      {children}
    </span>
  );
}

// GradedPoints: each key point with Claude's mark and evidence quote, and your tick when you ticked any.
function GradedPoints({ design, grade }: { design: NapkinDesignReveal; grade: NapkinGrade }) {
  const showTicks = design.ticks.points.length > 0;
  return (
    <ul className="m-0 list-none p-0">
      {design.points.map(point => {
        const mark = grade.points.find(each => each.id === point.id);
        const ticked = design.ticks.points.includes(point.id);
        return (
          <li
            key={point.id}
            className="grid grid-cols-[22px_minmax(0,1fr)_auto] items-start gap-2.5 border-b border-ink-14 py-2.5 text-[14.5px]"
          >
            <MarkBox mark={mark?.mark ?? 'miss'} />
            <span className="min-w-0">
              {point.text}
              {mark?.quote && <Quote>{mark.quote}</Quote>}
              <span className="mt-1.5 flex flex-wrap items-center gap-2">
                <span className="font-mono text-[10.5px] tracking-[0.08em] text-ink-60 uppercase">
                  {MARK_LABEL[mark?.mark ?? 'miss']}
                </span>
                {showTicks && ticked && <Chip>you ticked</Chip>}
                <Chip>{conceptLabel(point.concept)}</Chip>
              </span>
            </span>
            <Weight>{point.weight}</Weight>
          </li>
        );
      })}
    </ul>
  );
}

function GradeDetails({ design, grade }: { design: NapkinDesignReveal; grade: NapkinGrade }) {
  const flagText = (id: string) => design.flags.find(flag => flag.id === id)?.text ?? id;
  return (
    <>
      <section aria-label="Red flags found" className="grid gap-1">
        <Label as="p" className="m-0">
          Red flags found
        </Label>
        {grade.flags.length === 0 ? (
          <p className="m-0 text-[14.5px] text-ink-60">None.</p>
        ) : (
          <ul className="m-0 list-none p-0">
            {grade.flags.map(flag => (
              <li
                key={flag.id}
                className="grid grid-cols-[minmax(0,1fr)_auto] gap-2.5 border-b border-ink-14 py-2.5 text-[14.5px]"
              >
                <span className="min-w-0 text-accent">
                  {flagText(flag.id)}
                  <Quote accent>{flag.quote}</Quote>
                </span>
                <Weight accent>−{RED_FLAG_PENALTY}</Weight>
              </li>
            ))}
          </ul>
        )}
      </section>
      {grade.numbers.length > 0 && (
        <section aria-label="Number checks" className="grid gap-1">
          <Label as="p" className="m-0">
            Number checks
          </Label>
          <ul className="m-0 list-none p-0">
            {grade.numbers.map((check, i) => (
              <li
                key={`${check.label}:${String(i)}`}
                className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 border-b border-ink-14 py-2 text-[14.5px]"
              >
                <span className="font-mono">“{check.quote}”</span>
                <span className="text-ink-60">
                  {check.label} · {check.value}
                </span>
                <span
                  className={cn(
                    'ml-auto font-mono text-[10.5px] tracking-[0.08em] uppercase',
                    check.mark === 'off' ? 'text-accent' : 'text-ink-60',
                  )}
                >
                  {check.mark === 'off' ? 'off' : 'ok'}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}
      <div className="grid gap-4 md:grid-cols-2">
        {[
          { title: 'Strengths', items: grade.strengths },
          { title: 'Say next time', items: grade.gaps },
        ].map(group => (
          <section key={group.title} aria-label={group.title} className="grid content-start gap-1.5">
            <Label as="p" className="m-0">
              {group.title}
            </Label>
            <ul className="m-0 grid list-disc gap-1 pl-5 text-[14.5px] leading-[1.5]">
              {group.items.map(item => (
                <li key={item}>{item}</li>
              ))}
            </ul>
          </section>
        ))}
      </div>
    </>
  );
}

/** KeyPointFeedback: an answered design step, by its status. */
export function KeyPointFeedback({
  design,
  score = null,
  points = 0,
  last = false,
  busy = false,
  takeFocus = false,
  onSave,
  onTicks,
  onRegrade,
  onNext,
}: {
  design: NapkinDesignReveal;
  /** The step's score and XP, set once graded. */
  score?: number | null;
  points?: number;
  last?: boolean;
  busy?: boolean;
  /** Focus the first key point (or Next once nothing is left to tick), as when Done lands here. */
  takeFocus?: boolean;
  /** Saves the ticks as the self-check; resolves true once saved. */
  onSave?: (ticks: NapkinTicks) => Promise<boolean>;
  /** Keeps the ticks made while Claude grades (or after grading failed), for the comparison with the grade. */
  onTicks?: (ticks: NapkinTicks) => void;
  onRegrade?: () => void;
  onNext?: () => void;
}) {
  const [ticked, setTicked] = useState<NapkinTicks>(design.ticks);
  const pointList = useRef<HTMLUListElement>(null);
  const next = useRef<HTMLButtonElement>(null);
  const status = design.status;
  const waiting = (status === 'pending' || status === 'failed') && onTicks !== undefined;
  const locked = status === 'self' ? design.saved || !onSave : !waiting;
  const shown = locked ? design.ticks : ticked;

  useEffect(() => {
    if (!takeFocus) return;
    if (locked) next.current?.focus({ preventScroll: true });
    else pointList.current?.querySelector('input')?.focus({ preventScroll: true });
  }, [takeFocus, locked]);

  const save = async () => {
    if (onSave && (await onSave(ticked))) next.current?.focus({ preventScroll: true });
  };
  const toggle = (change: (now: NapkinTicks) => NapkinTicks) => {
    const changed = change(ticked);
    setTicked(changed);
    if (waiting) onTicks(changed);
  };

  let head: ReactNode;
  switch (design.status) {
    case 'shown':
      head = (
        <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
          <span className="text-[17px] font-medium">Key points and a model answer</span>
          <span className="font-mono text-[13px] text-ink-60">skipped · not scored</span>
        </div>
      );
      break;
    case 'self':
      head = (
        <div className="grid gap-1.5">
          <Label as="p" className="m-0">
            {fallbackText(design.reason)}
          </Label>
          <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
            <span aria-live="polite" className="font-mono text-[40px] leading-none tabular-nums">
              {design.saved ? (design.selfScore ?? 0) : selfCheckScore(design, ticked)}
              <small className="text-sm text-ink-60">/100</small>
            </span>
            <span className="text-[17px] font-medium">
              {design.saved ? 'Self-check saved' : locked ? 'Self-check not saved' : 'Tick what you covered'}
            </span>
            <span className="font-mono text-[13px] text-ink-60">self-graded · not counted toward XP or unlocks</span>
          </div>
        </div>
      );
      break;
    case 'pending':
      head = (
        <div className="grid gap-1.5">
          <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
            <span className="text-[17px] font-medium">Grading…</span>
            <span className="font-mono text-[13px] text-ink-60">Claude is reading your answer</span>
          </div>
          <p className="m-0 text-[14.5px] text-ink-60">
            {design.hold
              ? holdText(design.hold, design.holdReason)
              : 'While you wait, tick what you think you covered. The model answer shows once the grade is in.'}
          </p>
        </div>
      );
      break;
    case 'graded':
      head = (
        <div className="grid gap-1.5">
          <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
            <span className="font-mono text-[40px] leading-none tabular-nums">
              {score ?? 0}
              <small className="text-sm text-ink-60">/100</small>
            </span>
            <span className="text-[17px] font-medium">Graded by Claude</span>
            <span className="font-mono text-[13px] text-ink-60">+{points} XP</span>
          </div>
          {design.ticks.points.length > 0 && (
            <p className="ui-note m-0 !text-[18px]">{tickComparison(design.ticks, design.grade)}</p>
          )}
        </div>
      );
      break;
    case 'failed':
      head = (
        <div className="grid gap-2">
          <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
            <span className="text-[17px] font-medium text-accent">Grading failed</span>
            <span className="font-mono text-[13px] break-words text-ink-60">{design.error}</span>
          </div>
          {design.hold && design.hold !== 'paused' ? (
            <p className="m-0 text-[14.5px] text-ink-60">{holdText(design.hold, design.holdReason)}</p>
          ) : (
            onRegrade && (
              <div>
                <Button disabled={busy} onClick={onRegrade}>
                  Re-grade
                </Button>
              </div>
            )
          )}
        </div>
      );
      break;
  }

  return (
    <section aria-label="Answer" className="grid gap-4 border-t border-ink-30 pt-4">
      {head}
      {design.status === 'graded' ? (
        <>
          <section aria-label="Key points" className="grid gap-1">
            <Label as="p" className="m-0">
              Key points · graded by Claude
            </Label>
            <GradedPoints design={design} grade={design.grade} />
          </section>
          <GradeDetails design={design} grade={design.grade} />
        </>
      ) : (
        <>
          <section aria-label="Key points" className="grid gap-1">
            <Label as="p" className="m-0">
              Key points · did you say this?
            </Label>
            <ul ref={pointList} className="m-0 list-none p-0">
              {design.points.map(point => (
                <TickRow
                  key={point.id}
                  checked={shown.points.includes(point.id)}
                  locked={locked || busy}
                  onChange={on => {
                    toggle(now => ({ ...now, points: toggleTick(now.points, point.id, on) }));
                  }}
                  aside={
                    <>
                      <Chip>{conceptLabel(point.concept)}</Chip>
                      <Weight>{point.weight}</Weight>
                    </>
                  }
                >
                  {point.text}
                </TickRow>
              ))}
            </ul>
          </section>
          <section aria-label="Red flags" className="grid gap-1">
            <Label as="p" className="m-0">
              Red flags · did you say this?
            </Label>
            <ul className="m-0 list-none p-0">
              {design.flags.map(flag => (
                <TickRow
                  key={flag.id}
                  checked={shown.flags.includes(flag.id)}
                  locked={locked || busy}
                  onChange={on => {
                    toggle(now => ({ ...now, flags: toggleTick(now.flags, flag.id, on) }));
                  }}
                  aside={<Weight accent>−{RED_FLAG_PENALTY}</Weight>}
                >
                  {flag.text}
                </TickRow>
              ))}
            </ul>
          </section>
        </>
      )}
      {design.model !== null && (
        <div className="grid gap-1.5">
          <Label as="p" className="m-0">
            Model answer
          </Label>
          <p className="m-0 max-w-[68ch] text-[15px] leading-[1.6] text-pretty">{design.model}</p>
        </div>
      )}
      {design.followUp !== null && (
        <div className="grid gap-0.5 border-l-2 border-accent py-1 pl-3.5">
          <Label as="p" className="m-0">
            Interviewer follows up
          </Label>
          <p className="ui-note m-0 !text-[18px] leading-[1.35]">{design.followUp}</p>
        </div>
      )}
      {onNext && (
        <div className="flex flex-wrap justify-end gap-2.5">
          {design.status === 'self' && !design.saved && (
            <Button
              disabled={busy}
              onClick={() => {
                void save();
              }}
            >
              Save self-check
            </Button>
          )}
          <button ref={next} type="button" className={buttonClassName({ variant: 'primary' })} onClick={onNext}>
            {last ? 'Finish' : 'Next'}
          </button>
        </div>
      )}
    </section>
  );
}
