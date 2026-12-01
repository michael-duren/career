import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Button, Checkbox, Label, buttonClassName } from '../ui';
import type { NapkinDesignReveal, NapkinTicks } from '../../lib/napkin/api';
import { RED_FLAG_PENALTY, selfCheckScore, toggleTick } from '../../lib/napkin/play';
import { Chip } from './QuestionParts';

// KeyPointFeedback: the answered design step (docs/napkin/spec.md, "Self-check"). It draws the self-check:
// a live score, the key points and red flags as checkboxes, the model answer, the follow-up as a
// handwritten accent note, Save self-check and Next. After Show answer the same rubric is read-only and
// unscored. Claude grading (#227) adds the grading wait and the AI reveal for the other statuses; until
// then a design answer is always a self-check, and the self-check stays the fallback.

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

/**
 * KeyPointFeedback: the self-check of an answered design step, or its read-only rubric once skipped.
 * Without onSave and onNext (a history replay) it is read-only, with no buttons.
 */
export function KeyPointFeedback({
  design,
  skipped,
  last = false,
  busy = false,
  takeFocus = false,
  onSave,
  onNext,
}: {
  design: NapkinDesignReveal;
  skipped: boolean;
  last?: boolean;
  busy?: boolean;
  /** Focus the first key point (or Next once nothing is left to tick), as when Done lands here. */
  takeFocus?: boolean;
  /** Saves the ticks as the self-check; resolves true once saved. */
  onSave?: (ticks: NapkinTicks) => Promise<boolean>;
  onNext?: () => void;
}) {
  const [ticked, setTicked] = useState<NapkinTicks>(design.ticks);
  const pointList = useRef<HTMLUListElement>(null);
  const next = useRef<HTMLButtonElement>(null);
  const selfCheck = design.status === 'self' && !skipped;
  const locked = !selfCheck || design.saved || !onSave;
  const shown = locked ? design.ticks : ticked;
  const score = design.saved ? (design.selfScore ?? 0) : selfCheckScore(design, ticked);

  useEffect(() => {
    if (!takeFocus) return;
    if (locked) next.current?.focus({ preventScroll: true });
    else pointList.current?.querySelector('input')?.focus({ preventScroll: true });
  }, [takeFocus, locked]);

  const save = async () => {
    if (onSave && (await onSave(ticked))) next.current?.focus({ preventScroll: true });
  };

  return (
    <section aria-label="Answer" className="grid gap-4 border-t border-ink-30 pt-4">
      {selfCheck ? (
        <div className="grid gap-1.5">
          <Label as="p" className="m-0">
            AI grading is off · check yourself
          </Label>
          <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
            <span aria-live="polite" className="font-mono text-[40px] leading-none tabular-nums">
              {score}
              <small className="text-sm text-ink-60">/100</small>
            </span>
            <span className="text-[17px] font-medium">
              {design.saved ? 'Self-check saved' : locked ? 'Self-check not saved' : 'Tick what you covered'}
            </span>
            <span className="font-mono text-[13px] text-ink-60">self-graded · not counted toward XP or unlocks</span>
          </div>
        </div>
      ) : (
        <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
          <span className="text-[17px] font-medium">Key points and a model answer</span>
          <span className="font-mono text-[13px] text-ink-60">{skipped ? 'skipped · not scored' : 'not scored'}</span>
        </div>
      )}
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
                setTicked(now => ({ ...now, points: toggleTick(now.points, point.id, on) }));
              }}
              aside={
                <>
                  <Chip>{conceptLabel(point.concept)}</Chip>
                  <span className="min-w-7 text-right font-mono text-[13px] font-medium tabular-nums">
                    {point.weight}
                  </span>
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
                setTicked(now => ({ ...now, flags: toggleTick(now.flags, flag.id, on) }));
              }}
              aside={
                <span className="min-w-7 text-right font-mono text-[13px] font-medium text-accent tabular-nums">
                  −{RED_FLAG_PENALTY}
                </span>
              }
            >
              {flag.text}
            </TickRow>
          ))}
        </ul>
      </section>
      <div className="grid gap-1.5">
        <Label as="p" className="m-0">
          Model answer
        </Label>
        <p className="m-0 max-w-[68ch] text-[15px] leading-[1.6] text-pretty">{design.model}</p>
      </div>
      <div className="grid gap-0.5 border-l-2 border-accent py-1 pl-3.5">
        <Label as="p" className="m-0">
          Interviewer follows up
        </Label>
        <p className="ui-note m-0 !text-[18px] leading-[1.35]">{design.followUp}</p>
      </div>
      {onNext && (
        <div className="flex flex-wrap justify-end gap-2.5">
          {!locked && (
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
