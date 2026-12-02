import { useCallback, useEffect, useRef, useState } from 'react';
import { Button, Label, TickScale } from '../ui';
import {
  NapkinApiError,
  answerStep,
  loadProgress,
  loadSheet,
  readRound,
  readStep,
  regrade,
  resumeOrStart,
  saveTicks,
  startRound,
  type NapkinProgress,
  type NapkinReveal,
  type NapkinSheet,
  type NapkinTemplate,
  type NapkinTicks,
} from '../../lib/napkin/api';
import {
  FIRST_DRILL,
  GRADING_POLL_MS,
  HELD_POLL_MS,
  POLL_ALERT_AFTER,
  advance,
  againTemplate,
  applyAnswer,
  applyReveal,
  gradePending,
  isLastStep,
  openRound,
  summaryPending,
  type GameRound,
} from '../../lib/napkin/play';
import { NapkinHeader } from './NapkinHeader';
import { NapkinRail } from './NapkinRail';
import { NapkinStep, type StepAnswer, type StepFocus } from './NapkinStep';
import { ScenarioFacts } from './QuestionParts';
import { RoundSummary } from './RoundSummary';

// NapkinGame: the /napkin play page (docs/napkin/spec.md, "Core loop" and "Pages"). Left, the current
// drill or scenario step, or the round's summary; right (below on phones), the rail. It resumes the
// unfinished round, otherwise opens on a tier 1 drill. The server grades every answer; this page only
// sends what was typed or picked and draws what comes back. While Claude grades a design answer it polls
// the step (or, once the round is finished, the round for its summary) until the grade lands.

// Client errors a poll may get past by asking again: a request timeout and a rate limit.
const TRANSIENT = new Set([408, 429]);

const message = (error: unknown, fallback: string) => (error instanceof Error ? error.message : fallback);
const stepKey = (game: GameRound) => `${String(game.round.id)}:${String(game.current)}`;

function announce(reveal: NapkinReveal): string {
  if (reveal.skipped) return 'Answer shown, not scored.';
  if (reveal.design?.status === 'pending') return 'Answer saved. Claude is grading it.';
  if (reveal.design?.status === 'failed') return 'Grading failed.';
  if (reveal.design?.status === 'graded') return `Graded by Claude: ${String(reveal.score ?? 0)} of 100.`;
  if (reveal.score === null) return 'Answer saved.';
  return `Score ${String(reveal.score)} of 100.${reveal.verdict ? ` ${reveal.verdict.text}.` : ''}`;
}

function Stats({ progress }: { progress: NapkinProgress | null }) {
  const stats = [
    { label: 'XP', value: progress ? String(progress.xp) : '—' },
    { label: 'Answered', value: progress ? String(progress.answered) : '—' },
    { label: 'Accuracy', value: progress?.accuracy !== null && progress ? `${String(progress.accuracy)}%` : '—' },
    { label: 'Tier', value: progress ? `${String(progress.highestTier)} / 5` : '—' },
  ];
  return (
    <dl className="m-0 flex gap-5 md:gap-6">
      {stats.map(stat => (
        <div key={stat.label} className="flex flex-col-reverse gap-0.5">
          <dd className="m-0 font-mono text-[20px] leading-tight tabular-nums">{stat.value}</dd>
          <Label as="dt">{stat.label}</Label>
        </div>
      ))}
    </dl>
  );
}

/** NapkinGame: the play area and the rail. */
export function NapkinGame() {
  const [game, setGame] = useState<GameRound | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [progress, setProgress] = useState<NapkinProgress | null>(null);
  const [progressError, setProgressError] = useState<string | null>(null);
  const [sheet, setSheet] = useState<NapkinSheet | null>(null);
  const [sheetError, setSheetError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // A neutral note, such as a step saved in another tab: shown as status text, not as an error.
  const [notice, setNotice] = useState<string | null>(null);
  const [sheetOpen, setSheetOpen] = useState(false);
  // The step that was unanswered while the numbers sheet was open: its answer is sent as open book.
  const [openBookStep, setOpenBookStep] = useState<string | null>(null);
  const [focus, setFocus] = useState<StepFocus>(null);
  const [announcement, setAnnouncement] = useState('');
  // Counts finished polls, so the next one is scheduled after each.
  const [polls, setPolls] = useState(0);
  // Why polling for a grade is failing, for the step or summary key it polls; stopped after a 4xx.
  const [pollError, setPollError] = useState<{ key: string; text: string; stopped: boolean } | null>(null);
  // Polls failed in a row, for the key they polled.
  const pollFailures = useRef({ key: '', count: 0 });
  // Set when the next poll should run at once rather than after the interval.
  const pollNow = useRef(false);
  // Orders the ticks kept while grading, so a slow response never replaces a newer one.
  const tickRequest = useRef(0);
  const play = useRef<HTMLElement>(null);

  const refreshProgress = useCallback(async () => {
    try {
      setProgress(await loadProgress());
      setProgressError(null);
    } catch (err) {
      setProgressError(message(err, 'Could not load your progress.'));
    }
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    const settle = <T,>(
      task: Promise<T>,
      done: (value: T) => void,
      failed: (text: string) => void,
      fallback: string,
    ) => {
      task.then(
        value => {
          if (!controller.signal.aborted) done(value);
        },
        (err: unknown) => {
          if (!controller.signal.aborted) failed(message(err, fallback));
        },
      );
    };
    settle(
      resumeOrStart(FIRST_DRILL),
      round => {
        setGame(openRound(round));
      },
      setLoadError,
      'Could not load a round.',
    );
    settle(loadSheet(), setSheet, setSheetError, 'Could not load the numbers sheet.');
    settle(loadProgress(), setProgress, setProgressError, 'Could not load your progress.');
    return () => {
      controller.abort();
    };
  }, []);

  const start = async (template: NapkinTemplate) => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const opened = openRound(await startRound(template));
      setGame(opened);
      setLoadError(null);
      setOpenBookStep(sheetOpen ? stepKey(opened) : null);
      setFocus('step');
      if ((play.current?.getBoundingClientRect().top ?? 0) < 0) play.current?.scrollIntoView({ block: 'start' });
      void refreshProgress();
    } catch (err) {
      setError(message(err, 'Could not start the round.'));
    } finally {
      setBusy(false);
    }
  };

  const answer = async (submission: StepAnswer) => {
    if (!game || busy) return;
    const { round, current } = game;
    const question = round.steps[current]?.question;
    if (!question) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const openBook = question.kind !== 'design' && openBookStep === stepKey(game);
      const result = await answerStep(round.id, current, { ...submission, openBook });
      setGame(now => (now?.round.id === round.id ? applyAnswer(now, current, result) : now));
      setFocus('next');
      setAnnouncement(announce(result.reveal));
      void refreshProgress();
    } catch (err) {
      if (err instanceof NapkinApiError && err.status === 409) {
        await reloadRound(round.id, {
          failure: 'This step was already answered and the round could not be reloaded. Refresh the page.',
        });
      } else {
        setError(message(err, 'Could not check the answer.'));
      }
    } finally {
      setBusy(false);
    }
  };

  // Saves the shown design step's ticks as its self-check, then refreshes the round's summary, which
  // shows the self-check score in its own stat.
  const saveSelfCheck = async (ticked: NapkinTicks): Promise<boolean> => {
    if (!game || busy) return false;
    const { round, current } = game;
    setBusy(true);
    setError(null);
    try {
      const { reveal } = await saveTicks(round.id, current, { ...ticked, save: true });
      setGame(now => (now?.round.id === round.id ? applyReveal(now, current, reveal) : now));
      setAnnouncement(`Self-check saved, ${String(reveal.design?.selfScore ?? 0)} of 100.`);
      try {
        const { summary } = await readRound(round.id);
        setGame(now => (now?.round.id === round.id ? applyReveal(now, current, reveal, summary) : now));
      } catch {
        setError('Self-check saved, but the round summary could not be refreshed. Reload the page.');
      }
      return true;
    } catch (err) {
      if (err instanceof NapkinApiError && err.status === 409) {
        await reloadRound(round.id, {
          notice: 'Already saved elsewhere. Showing the saved result.',
          failure: 'Could not load the saved result. Refresh the page.',
        });
      } else {
        setError(message(err, 'Could not save the self-check.'));
      }
      return false;
    } finally {
      setBusy(false);
    }
  };

  // Shows a round as the server has it after a 409 (the step was answered or saved elsewhere, e.g. another
  // tab), with notice when the change is worth a word, and failure when it cannot be reloaded.
  const reloadRound = async (id: number, { notice: note, failure }: { notice?: string; failure: string }) => {
    try {
      const reloaded = openRound(await readRound(id));
      setGame(reloaded);
      setError(null);
      setNotice(note ?? null);
      setOpenBookStep(sheetOpen && !reloaded.showSummary ? stepKey(reloaded) : null);
      setFocus(reloaded.showSummary ? 'summary' : 'step');
      void refreshProgress();
    } catch {
      setError(failure);
    }
  };

  // Keeps the ticks made while Claude grades the shown design step. Ticking never blocks the page; a tick
  // that lands after the grade (409) polls the step at once, to show it as it is now.
  const keepTicks = async (ticked: NapkinTicks) => {
    if (!game) return;
    const { round, current } = game;
    const request = ++tickRequest.current;
    try {
      const { reveal } = await saveTicks(round.id, current, { ...ticked, save: false });
      if (request === tickRequest.current)
        setGame(now => (now?.round.id === round.id ? applyReveal(now, current, reveal) : now));
    } catch (err) {
      if (err instanceof NapkinApiError && err.status === 409) {
        pollNow.current = true;
        setPollError(null);
        setPolls(n => n + 1);
      } else if (request === tickRequest.current) {
        setError(message(err, 'Could not keep your ticks.'));
      }
    }
  };

  // Queues Claude grading of the shown design step again after it failed.
  const regradeStep = async () => {
    if (!game || busy) return;
    const { round, current } = game;
    setBusy(true);
    setError(null);
    try {
      const { reveal } = await regrade(round.id, current);
      setGame(now => (now?.round.id === round.id ? applyReveal(now, current, reveal) : now));
      setPollError(null);
      setAnnouncement('Grading again.');
    } catch (err) {
      setError(message(err, 'Could not grade the answer again.'));
    } finally {
      setBusy(false);
    }
  };

  // While Claude grades the shown design step, poll it; once the round is finished, poll the round until
  // its summary has every score. Slower while grading waits on something that takes minutes (off, limit,
  // a pause).
  const shownReveal = game && !game.showSummary ? game.round.steps[game.current]?.reveal : null;
  const pollStep = gradePending(shownReveal);
  const pollSummary = Boolean(game?.showSummary && summaryPending(game.round.summary));
  const held = shownReveal?.design?.status === 'pending' && shownReveal.design.hold !== null;
  const pollRound = game?.round.id;
  const pollIndex = game?.current;
  const pollKey = `${String(pollRound)}:${String(pollIndex)}:${pollSummary ? 'summary' : 'step'}`;
  const pollHalted = pollError?.stopped === true && pollError.key === pollKey;
  useEffect(() => {
    const soon = pollNow.current;
    pollNow.current = false;
    if (pollRound === undefined || pollIndex === undefined || (!pollStep && !pollSummary) || pollHalted) return;
    let stopped = false;
    // Read through a function: a poll awaits, and the cleanup may have run meanwhile.
    const live = () => !stopped;
    const landed = (reveal: NapkinReveal) => {
      if (gradePending(reveal)) return;
      setAnnouncement(announce(reveal));
      void refreshProgress();
    };
    const poll = async () => {
      if (pollStep) {
        const { reveal } = await readStep(pollRound, pollIndex);
        if (!live()) return;
        setGame(now => (now?.round.id === pollRound ? applyReveal(now, pollIndex, reveal) : now));
        landed(reveal);
        if (!gradePending(reveal)) {
          const { summary } = await readRound(pollRound);
          if (live())
            setGame(now => (now?.round.id === pollRound ? applyReveal(now, pollIndex, reveal, summary) : now));
        }
        return;
      }
      const fresh = await readRound(pollRound);
      if (!live()) return;
      setGame(now => (now?.round.id === pollRound ? { ...now, round: fresh } : now));
      if (!summaryPending(fresh.summary)) void refreshProgress();
    };
    // A failed poll is tried again on the next one, since grading itself goes on on the server, and the
    // page says so after a few in a row. A 4xx other than a timeout or rate limit will not go away by asking
    // again, so it stops polling until the step is ticked or graded again.
    const failed = (err: unknown) => {
      const failures = pollFailures.current;
      pollFailures.current = { key: pollKey, count: (failures.key === pollKey ? failures.count : 0) + 1 };
      if (err instanceof NapkinApiError && err.status >= 400 && err.status < 500 && !TRANSIENT.has(err.status)) {
        setPollError({
          key: pollKey,
          text: `Could not check on the grade (${err.message}). Reload the page to check again.`,
          stopped: true,
        });
        return false;
      }
      if (pollFailures.current.count >= POLL_ALERT_AFTER)
        setPollError({
          key: pollKey,
          text: 'Could not check on the grade. Still trying; grading goes on on the server.',
          stopped: false,
        });
      return true;
    };
    const delay = soon ? 0 : held ? HELD_POLL_MS : GRADING_POLL_MS;
    const timer = window.setTimeout(() => {
      poll().then(
        () => {
          if (!live()) return;
          pollFailures.current = { key: pollKey, count: 0 };
          setPollError(null);
          setPolls(n => n + 1);
        },
        (err: unknown) => {
          if (live() && failed(err)) setPolls(n => n + 1);
        },
      );
    }, delay);
    return () => {
      stopped = true;
      window.clearTimeout(timer);
    };
  }, [pollRound, pollIndex, pollKey, pollStep, pollSummary, pollHalted, held, polls, refreshProgress]);

  const retryLoad = async () => {
    setBusy(true);
    setLoadError(null);
    try {
      setGame(openRound(await resumeOrStart(FIRST_DRILL)));
    } catch (err) {
      setLoadError(message(err, 'Could not load a round.'));
    } finally {
      setBusy(false);
    }
  };

  const next = () => {
    if (!game) return;
    const moved = advance(game);
    setGame(moved);
    setError(null);
    setNotice(null);
    if (moved.showSummary) {
      const score = moved.round.summary?.score ?? null;
      setFocus('summary');
      setAnnouncement(score === null ? 'Round finished, not scored.' : `Round finished, score ${String(score)}.`);
    } else {
      setOpenBookStep(sheetOpen ? stepKey(moved) : null);
      setFocus('step');
    }
  };

  const toggleSheet = (open: boolean) => {
    setSheetOpen(open);
    const step = game && !game.showSummary ? game.round.steps[game.current] : undefined;
    if (open && game && step && !step.reveal && step.question.kind !== 'design') setOpenBookStep(stepKey(game));
  };

  const answered = game ? game.round.steps.filter(step => step.reveal).length : 0;
  const summary = game?.showSummary ? game.round.summary : null;

  return (
    <>
      <NapkinHeader label="Back-of-envelope math · graded on orders of magnitude" title="Napkin math" current="play">
        <Stats progress={progress} />
      </NapkinHeader>
      <div className="mt-6 grid items-start gap-5 md:mt-[30px] lg:grid-cols-[minmax(0,1fr)_320px] xl:grid-cols-[minmax(0,1fr)_340px]">
        <section ref={play} aria-label="Play" className="ui-box flex min-w-0 scroll-mt-4 flex-col gap-4 p-4 md:p-6">
          <p className="ui-sr-only" aria-live="polite">
            {announcement}
          </p>
          {!game && !loadError && <p className="m-0 text-sm text-ink-60">Loading a round…</p>}
          {!game && loadError && (
            <div className="flex flex-col items-start gap-3">
              <p role="alert" className="m-0 text-sm text-accent">
                {loadError}
              </p>
              <Button
                disabled={busy}
                onClick={() => {
                  void retryLoad();
                }}
              >
                Try again
              </Button>
            </div>
          )}
          {game && summary && (
            <RoundSummary
              round={game.round}
              summary={summary}
              busy={busy}
              takeFocus={focus === 'summary'}
              onAgain={() => {
                void start(againTemplate(game.round));
              }}
              onMixed={() => {
                void start({ kind: 'drill', template: 'mixed' });
              }}
            />
          )}
          {game && !summary && (
            <>
              <div className="flex flex-wrap items-center justify-between gap-3">
                <Label as="p" className="m-0">
                  {game.round.title} · {game.current + 1}/{game.round.stepCount}
                </Label>
                <TickScale
                  count={game.round.stepCount}
                  filled={answered}
                  label={`${String(answered)} of ${String(game.round.stepCount)} answered`}
                  className="w-[120px]"
                />
              </div>
              <ScenarioFacts round={game.round} />
              <NapkinStep
                key={stepKey(game)}
                round={game.round}
                index={game.current}
                last={isLastStep(game, game.current)}
                openBook={openBookStep === stepKey(game)}
                busy={busy}
                error={error}
                focus={focus}
                onAnswer={submission => {
                  void answer(submission);
                }}
                onEdit={() => {
                  setError(null);
                }}
                onSaveTicks={saveSelfCheck}
                onTicks={ticked => {
                  void keepTicks(ticked);
                }}
                onRegrade={() => {
                  void regradeStep();
                }}
                onNext={next}
              />
            </>
          )}
          {error && (!game || summary) && (
            <p role="alert" className="m-0 font-mono text-[12.5px] text-accent">
              {error}
            </p>
          )}
          {pollError?.key === pollKey && (
            <p role="alert" className="m-0 font-mono text-[12.5px] text-accent">
              {pollError.text}
            </p>
          )}
          {notice && (
            <p role="status" className="m-0 font-mono text-[12.5px] text-ink-60">
              {notice}
            </p>
          )}
        </section>
        <NapkinRail
          progress={progress}
          progressError={progressError}
          sheet={sheet}
          sheetError={sheetError}
          busy={busy}
          onStart={template => {
            void start(template);
          }}
          onSheetToggle={toggleSheet}
        />
      </div>
    </>
  );
}
