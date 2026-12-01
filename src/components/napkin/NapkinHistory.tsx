import { useEffect, useState } from 'react';
import { Button } from '../ui';
import {
  loadHistory,
  readRound,
  type NapkinHistory as HistoryPage,
  type NapkinHistoryRound,
  type NapkinRound,
} from '../../lib/napkin/api';
import { replayHref, replayParam, roundFlags, roundWhen } from '../../lib/napkin/history';
import { cn } from '../../lib/utils';
import { NapkinHeader } from './NapkinHeader';
import { NapkinReplay } from './NapkinReplay';
import { Chip } from './QuestionParts';

// NapkinHistory: /napkin/history (docs/napkin/spec.md, "Pages"). The list of finished rounds, newest
// first (date, drill or scenario, score, XP, open book); ?round=<id> replays one with all its reveals.

const message = (error: unknown, fallback: string) => (error instanceof Error ? error.message : fallback);
const cell = 'border-b border-ink-14 px-2 py-2.5 align-baseline';
const headCell =
  'border-b border-ink-30 px-2 py-1.5 font-mono text-[10.5px] font-medium tracking-[0.1em] text-ink-60 uppercase';
const link = 'text-ink underline decoration-ink-30 underline-offset-4 hover:text-ink-hover';

function Flags({ round }: { round: NapkinHistoryRound }) {
  const flags = roundFlags(round);
  if (flags.length === 0) return null;
  return (
    <span className="flex flex-wrap gap-1.5">
      {flags.map(flag => (
        <Chip key={flag} warn={flag === 'open book'}>
          {flag}
        </Chip>
      ))}
    </span>
  );
}

/** HistoryTable: finished rounds, each linking to its replay. The date sits under the title on phones. */
export function HistoryTable({ rounds }: { rounds: readonly NapkinHistoryRound[] }) {
  return (
    <div className="overflow-x-auto">
      <table className="w-full border-collapse text-sm">
        <caption className="ui-sr-only">Finished rounds, newest first</caption>
        <thead>
          <tr>
            <th scope="col" className={cn(headCell, 'text-left max-md:hidden')}>
              Date
            </th>
            <th scope="col" className={cn(headCell, 'text-left')}>
              Round
            </th>
            <th scope="col" className={cn(headCell, 'text-right')}>
              Score
            </th>
            <th scope="col" className={cn(headCell, 'text-right')}>
              XP
            </th>
          </tr>
        </thead>
        <tbody>
          {rounds.map(round => {
            const when = roundWhen(round.finishedAt ?? round.startedAt);
            return (
              <tr key={round.id}>
                <td className={cn(cell, 'font-mono text-[12.5px] whitespace-nowrap text-ink-60 max-md:hidden')}>
                  {when}
                </td>
                <td className={cn(cell, 'min-w-0')}>
                  <span className="flex flex-col gap-1">
                    <a href={replayHref(round.id)} className={link}>
                      {round.title}
                      <span className="ui-sr-only">, replay the round from {when}</span>
                    </a>
                    <span className="font-mono text-[11.5px] text-ink-60 md:hidden">{when}</span>
                    <Flags round={round} />
                  </span>
                </td>
                <td className={cn(cell, 'text-right font-mono text-[18px] whitespace-nowrap tabular-nums')}>
                  {round.score ?? '—'}
                </td>
                <td className={cn(cell, 'text-right font-mono whitespace-nowrap tabular-nums')}>+{round.xp}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

/** HistoryList: the table, its empty and error states, and Load more. */
export function HistoryList({
  page,
  error,
  busy,
  onMore,
}: {
  page: HistoryPage | null;
  error: string | null;
  busy: boolean;
  onMore: () => void;
}) {
  return (
    <div className="flex flex-col gap-4">
      {!page && !error && <p className="m-0 text-sm text-ink-60">Loading your rounds…</p>}
      {page?.rounds.length === 0 && (
        <p className="m-0 text-ink-60">
          No finished rounds yet.{' '}
          <a className={link} href="/napkin">
            Play a drill.
          </a>
        </p>
      )}
      {page && page.rounds.length > 0 && <HistoryTable rounds={page.rounds} />}
      {error && (
        <p role="alert" className="m-0 text-sm text-accent">
          {error}
        </p>
      )}
      {(page?.nextOffset ?? null) !== null && (
        <Button className="self-start" disabled={busy} onClick={onMore}>
          Load more
        </Button>
      )}
    </div>
  );
}

function Replay({ id }: { id: number }) {
  const [round, setRound] = useState<NapkinRound | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    readRound(id).then(
      value => {
        if (live) setRound(value);
      },
      (err: unknown) => {
        if (live) setError(message(err, 'Could not load the round.'));
      },
    );
    return () => {
      live = false;
    };
  }, [id]);
  return (
    <div className="flex flex-col gap-5">
      <a href="/napkin/history" className="ui-label self-start no-underline hover:!text-ink">
        ← All rounds
      </a>
      {!round && !error && <p className="m-0 text-sm text-ink-60">Loading the round…</p>}
      {error && (
        <p role="alert" className="m-0 text-sm text-accent">
          {error}
        </p>
      )}
      {round && !round.finishedAt && (
        <p className="m-0 text-ink-60">
          This round is not finished yet.{' '}
          <a className={link} href="/napkin">
            Resume it on the play page.
          </a>
        </p>
      )}
      {round?.finishedAt && (
        <section aria-label="Replay" className="ui-box flex min-w-0 flex-col gap-4 p-4 md:p-6">
          <NapkinReplay round={round} />
        </section>
      )}
    </div>
  );
}

function List() {
  const [page, setPage] = useState<HistoryPage | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let live = true;
    loadHistory().then(
      value => {
        if (live) setPage(value);
      },
      (err: unknown) => {
        if (live) setError(message(err, 'Could not load your rounds.'));
      },
    );
    return () => {
      live = false;
    };
  }, []);
  const more = async () => {
    const offset = page?.nextOffset ?? null;
    if (offset === null) return;
    setBusy(true);
    setError(null);
    try {
      const next = await loadHistory(offset);
      setPage(now => ({
        rounds: [...(now?.rounds ?? []), ...next.rounds.filter(r => !now?.rounds.some(old => old.id === r.id))],
        nextOffset: next.nextOffset,
      }));
    } catch (err) {
      setError(message(err, 'Could not load more rounds.'));
    } finally {
      setBusy(false);
    }
  };
  return (
    <HistoryList
      page={page}
      error={error}
      busy={busy}
      onMore={() => {
        void more();
      }}
    />
  );
}

/** NapkinHistory: the history list, or the replay ?round= asks for. */
export function NapkinHistory() {
  const [replay] = useState(() => replayParam(window.location.search));
  return (
    <>
      <NapkinHeader label="Napkin math · finished rounds" title="History" current="history" />
      <div className="mt-6 md:mt-[30px]">{replay === null ? <List /> : <Replay id={replay} />}</div>
    </>
  );
}
