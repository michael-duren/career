import { useEffect, useRef } from 'react';
import { Button, Label, SectionHeader } from '../ui';
import type { NapkinRound, NapkinRoundSummary } from '../../lib/napkin/api';
import { summaryNote } from '../../lib/napkin/play';
import { cn } from '../../lib/utils';
import { CapacitySketch } from './CapacitySketch';
import { Chip } from './QuestionParts';

// RoundSummary: a finished round's average, XP and (for a scenario) its capacity sketch, then one row per
// step. A design step's self-check has its own stat, apart from the average; a design step Claude is still
// grading reads "grading…" until its score lands. Without onAgain and onMixed (a history replay) it has no
// buttons.
export function RoundSummary({
  round,
  summary,
  busy = false,
  takeFocus = false,
  onAgain,
  onMixed,
}: {
  round: NapkinRound;
  summary: NapkinRoundSummary;
  busy?: boolean;
  /** Focus the heading, as when Finish lands here. */
  takeFocus?: boolean;
  onAgain?: () => void;
  onMixed?: () => void;
}) {
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (takeFocus) heading.current?.focus({ preventScroll: true });
  }, [takeFocus]);
  return (
    <div className="flex flex-col gap-5">
      <h2 ref={heading} tabIndex={-1} className="ui-label m-0 focus-visible:outline-2 focus-visible:outline-ink">
        {round.title} · done
      </h2>
      <div className="flex flex-wrap items-end gap-x-6 gap-y-3">
        <p className="m-0 font-mono text-[64px] leading-[0.9] tabular-nums">
          {summary.score ?? '—'}
          <small className="text-lg text-ink-60"> avg</small>
        </p>
        <div>
          <Label as="p" className="m-0">
            XP earned
          </Label>
          <p className="m-0 font-mono text-[22px]">+{summary.xp}</p>
        </div>
        {summary.selfCheck !== null && (
          <div>
            <Label as="p" className="m-0">
              Design · self-check
            </Label>
            <p className="m-0 font-mono text-[22px]">{summary.selfCheck}</p>
          </div>
        )}
        <p className="ui-note m-0 max-w-[36ch] !text-[18px]">{summaryNote(summary.score)}</p>
      </div>
      {summary.sketch && (
        <section aria-labelledby="napkin-sketch-heading" className="flex flex-col gap-3">
          <SectionHeader id="napkin-sketch-heading" title="Capacity sketch" level={3} />
          <CapacitySketch visual={summary.sketch} />
        </section>
      )}
      <div className="overflow-x-auto">
        <table className="w-full border-collapse text-sm">
          <thead>
            <tr>
              {['#', 'Skill', 'Score', 'XP'].map((heading, i) => (
                <th
                  key={heading}
                  scope="col"
                  className={cn(
                    'border-b border-ink-30 px-2 py-1.5 font-mono text-[10.5px] font-medium tracking-[0.1em] text-ink-60 uppercase',
                    i === 1 ? 'text-left' : 'text-right',
                  )}
                >
                  {heading}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {summary.rows.map(row => {
              const low = !row.skipped && !row.selfCheck && row.score !== null && row.score < 70;
              return (
                <tr key={row.index}>
                  <td className="border-b border-ink-14 px-2 py-[7px] text-right font-mono tabular-nums">
                    {row.index + 1}
                  </td>
                  <td className="border-b border-ink-14 px-2 py-[7px]">
                    <span className="flex flex-wrap items-center gap-1.5">
                      {row.skillName}
                      {row.openBook && <Chip warn>open</Chip>}
                      {row.selfCheck && <Chip>self-check</Chip>}
                    </span>
                  </td>
                  <td
                    className={cn(
                      'border-b border-ink-14 px-2 py-[7px] text-right font-mono whitespace-nowrap tabular-nums',
                      low && 'text-accent',
                    )}
                  >
                    {row.skipped ? 'skip' : row.pending ? 'grading…' : (row.score ?? '—')}
                  </td>
                  <td className="border-b border-ink-14 px-2 py-[7px] text-right font-mono whitespace-nowrap tabular-nums">
                    +{row.points}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {onAgain && onMixed && (
        <div className="flex flex-wrap justify-end gap-2.5">
          <Button variant="primary" disabled={busy} onClick={onAgain}>
            {round.kind === 'scenario' ? 'Same scenario, new numbers' : 'Another drill'}
          </Button>
          <Button disabled={busy} onClick={onMixed}>
            Mixed drill
          </Button>
        </div>
      )}
    </div>
  );
}
