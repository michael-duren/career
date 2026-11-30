import type { ReactNode } from 'react';
import { Box, Button, Progress, SectionHeader } from '../ui';
import type { NapkinProgress, NapkinSheet, NapkinTemplate } from '../../lib/napkin/api';
import { DRILL_TIERS, NAPKIN_SCENARIOS, TIER_ICONS } from '../../lib/napkin/play';
import { cn } from '../../lib/utils';
import { NapkinIcon } from './NapkinIcon';

// The play page's right rail (docs/napkin/spec.md, "Pages"): the ladder, MIXED DRILL, the scenarios,
// the weakest skills with practice drills, and the numbers sheet. On phones it sits below the play area
// and the ladder becomes a row of tier chips.

type Rung = NapkinProgress['ladder'][number];

const lockLabel = 'font-mono text-[10.5px] tracking-[0.08em] text-ink-60 uppercase';

function RailSection({ title, meta, children }: { title: string; meta?: ReactNode; children: ReactNode }) {
  return (
    <Box as="section" aria-label={title} className="flex min-w-0 flex-col gap-3 p-4 md:p-5">
      <SectionHeader title={title} meta={meta} level={2} />
      {children}
    </Box>
  );
}

// The last-5 average on a measurement line, with the dashed accent mark at the 75 that unlocks the next tier.
function UnlockBar({ rung }: { rung: Rung }) {
  return (
    <span className="relative block">
      <Progress
        value={rung.average ?? 0}
        max={100}
        label={`Tier ${String(rung.n)} last ${String(rung.answers)} average`}
      />
      <span aria-hidden="true" className="absolute -top-1 -bottom-1 left-3/4 border-l border-dashed border-accent" />
    </span>
  );
}

function RungAction({ rung, busy, onStart }: { rung: Rung; busy: boolean; onStart: (t: NapkinTemplate) => void }) {
  if (!rung.open) return <span className={lockLabel}>locked</span>;
  if (rung.n > DRILL_TIERS) return <span className={lockLabel}>below</span>;
  return (
    <Button
      size="sm"
      disabled={busy}
      aria-label={`Drill tier ${String(rung.n)} ${rung.name}`}
      onClick={() => {
        onStart({ kind: 'drill', template: `tier:${String(rung.n)}` });
      }}
    >
      Drill
    </Button>
  );
}

function Ladder({
  progress,
  busy,
  onStart,
}: {
  progress: NapkinProgress;
  busy: boolean;
  onStart: (t: NapkinTemplate) => void;
}) {
  return (
    <>
      <ol className="m-0 hidden list-none p-0 lg:block">
        {progress.ladder.map(rung => (
          <li
            key={rung.n}
            className="grid grid-cols-[28px_minmax(0,1fr)_auto] items-center gap-x-2.5 gap-y-1 border-b border-ink-14 py-2.5 last:border-b-0"
          >
            <NapkinIcon
              name={TIER_ICONS[rung.n] ?? 'decision'}
              size={22}
              className={cn('row-span-3 self-start', !rung.open && 'text-ink-60')}
            />
            <span className={cn('text-[14.5px] font-medium', !rung.open && 'text-ink-60')}>
              {rung.name}
              {rung.average !== null && (
                <span className="font-mono text-[11px] font-normal text-ink-60"> · {rung.average}</span>
              )}
            </span>
            <span className="row-span-3 self-center">
              <RungAction rung={rung} busy={busy} onStart={onStart} />
            </span>
            <span className="text-[12.5px] leading-[1.35] text-ink-60">{rung.description}</span>
            <UnlockBar rung={rung} />
          </li>
        ))}
      </ol>
      <ul aria-label="Tiers" className="m-0 flex list-none flex-wrap gap-2 p-0 lg:hidden">
        {progress.ladder
          .filter(rung => rung.n <= DRILL_TIERS)
          .map(rung => (
            <li key={rung.n}>
              <Button
                size="sm"
                disabled={busy || !rung.open}
                aria-label={
                  rung.open
                    ? `Drill tier ${String(rung.n)} ${rung.name}`
                    : `Tier ${String(rung.n)} ${rung.name}, locked`
                }
                onClick={() => {
                  onStart({ kind: 'drill', template: `tier:${String(rung.n)}` });
                }}
                className="gap-1.5"
              >
                <NapkinIcon name={TIER_ICONS[rung.n] ?? 'decision'} size={14} />
                {rung.n} {rung.name}
                {rung.open ? (rung.average !== null ? ` · ${String(rung.average)}` : '') : ' · locked'}
              </Button>
            </li>
          ))}
      </ul>
    </>
  );
}

// The numbers sheet, collapsed. Opening it while a question is unanswered marks that question open book.
function NumbersSheet({
  sheet,
  sheetError,
  onToggle,
}: {
  sheet: NapkinSheet | null;
  sheetError: string | null;
  onToggle: (open: boolean) => void;
}) {
  return (
    <Box as="section" aria-label="Numbers to know" className="min-w-0 p-4 md:p-5">
      <details
        className="group"
        onToggle={event => {
          onToggle(event.currentTarget.open);
        }}
      >
        <summary className="flex min-h-11 cursor-pointer list-none items-center justify-between gap-2 [&::-webkit-details-marker]:hidden">
          <span className="ui-section-header__title">Numbers to know</span>
          <span className="ui-note">peeking = ×0.75 pts</span>
        </summary>
        <div className="mt-2 flex flex-col gap-3.5">
          {sheetError && <p className="m-0 text-sm text-accent">{sheetError}</p>}
          {!sheet && !sheetError && <p className="m-0 text-sm text-ink-60">Loading the sheet…</p>}
          {sheet?.groups.map(group => (
            <div key={group.name} className="flex flex-col gap-1">
              <h3 className="m-0 flex items-center gap-1.5 font-mono text-[10.5px] font-medium tracking-[0.1em] text-ink-60 uppercase">
                <NapkinIcon name={group.icon} size={14} />
                {group.name}
              </h3>
              <dl className="m-0 grid grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)] gap-x-2.5 gap-y-1 text-[13px]">
                {group.rows.map(row => (
                  <div key={row.label} className="contents">
                    <dt className="text-ink-60">{row.label}</dt>
                    <dd className="m-0 font-mono text-[12px]">
                      {row.value}
                      {row.scale && <span className="ui-note block !text-[13px]">{row.scale}</span>}
                    </dd>
                  </div>
                ))}
              </dl>
            </div>
          ))}
        </div>
      </details>
    </Box>
  );
}

/** NapkinRail: the ladder, mixed drill, scenarios, weakest skills and numbers sheet. */
export function NapkinRail({
  progress,
  progressError,
  sheet,
  sheetError,
  busy,
  onStart,
  onSheetToggle,
}: {
  progress: NapkinProgress | null;
  progressError: string | null;
  sheet: NapkinSheet | null;
  sheetError: string | null;
  busy: boolean;
  onStart: (template: NapkinTemplate) => void;
  onSheetToggle: (open: boolean) => void;
}) {
  const scenariosOpen = progress?.ladder.find(rung => rung.n === DRILL_TIERS + 1)?.open ?? false;
  return (
    <aside aria-label="Napkin rounds" className="flex min-w-0 flex-col gap-5">
      <RailSection title="Ladder" meta="unlock at 75 avg over 5">
        {progress && <Ladder progress={progress} busy={busy} onStart={onStart} />}
        {!progress && (
          <p className={cn('m-0 text-sm', progressError ? 'text-accent' : 'text-ink-60')}>
            {progressError ?? 'Loading your progress…'}
          </p>
        )}
        <Button
          variant="primary"
          disabled={busy}
          onClick={() => {
            onStart({ kind: 'drill', template: 'mixed' });
          }}
        >
          Mixed drill · weakest first
        </Button>
      </RailSection>
      <RailSection title="Scenarios" meta="tier 5">
        {!scenariosOpen && (
          <p className="m-0 text-[13.5px] text-ink-60">
            Preview: open before unlock. Use Show answer to click through without solving.
          </p>
        )}
        <ul className="m-0 grid list-none gap-2 p-0">
          {NAPKIN_SCENARIOS.map(scenario => (
            <li
              key={scenario.id}
              className="flex items-center justify-between gap-2.5 border border-ink-14 py-2 pr-2 pl-2.5"
            >
              <span className="min-w-0">
                <span className="block text-sm font-medium">{scenario.name}</span>
                <span className="block text-[12.5px] text-ink-60">{scenario.sub}</span>
              </span>
              <Button
                size="sm"
                disabled={busy}
                aria-label={`Start ${scenario.name}`}
                onClick={() => {
                  onStart({ kind: 'scenario', template: scenario.id });
                }}
              >
                Start
              </Button>
            </li>
          ))}
        </ul>
      </RailSection>
      <RailSection title="Weakest skills">
        {progress?.weakest.length === 0 && (
          <p className="m-0 text-[13.5px] text-ink-60">
            Answer a few questions; skills you miss most show up here with a practice drill.
          </p>
        )}
        {progress && progress.weakest.length > 0 && (
          <ul className="m-0 list-none p-0">
            {progress.weakest.map(skill => (
              <li
                key={skill.skill}
                className="flex items-center justify-between gap-2 border-b border-ink-14 py-1.5 text-sm last:border-b-0"
              >
                <span className="flex min-w-0 items-center gap-2">
                  <NapkinIcon name={skill.icon} size={16} className="flex-none" />
                  {skill.name}
                </span>
                <span className="flex flex-none items-center gap-2.5">
                  <span className={cn('font-mono tabular-nums', skill.score < 70 && 'text-accent')}>
                    {skill.score}
                    {skill.score < 70 && <span className="ml-1 text-[10.5px] uppercase">low</span>}
                  </span>
                  <Button
                    size="sm"
                    disabled={busy}
                    aria-label={`Practice ${skill.name}`}
                    onClick={() => {
                      onStart({ kind: 'drill', template: `skill:${skill.skill}` });
                    }}
                  >
                    Practice
                  </Button>
                </span>
              </li>
            ))}
          </ul>
        )}
      </RailSection>
      <NumbersSheet sheet={sheet} sheetError={sheetError} onToggle={onSheetToggle} />
    </aside>
  );
}
