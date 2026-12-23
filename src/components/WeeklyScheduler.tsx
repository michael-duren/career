import { useCallback, useEffect, useRef, useState, type MouseEvent } from 'react';
import {
  copySessionItem,
  notesChange,
  NOTES_MAX_LENGTH,
  pasteSessionItem,
  type CopiedSessionItem,
  quickAddSlot,
  addDays,
  clockLabel,
  draftMutation,
  editsAsPlan,
  localFields,
  localInstant,
  mondayOf,
  SchedulerError,
  schedulerRequest,
  weekSchema,
  withEndAfterStart,
  withSchedulingDate,
  zonedDate,
  type Assignment,
  type Mutation,
  type SchedulerSession,
  type SchedulerWeek,
  type SessionDraft,
} from '../lib/scheduler';
import { type PlacementResult } from '../lib/scheduler-placement';
import { WeeklySchedulerGrid, type SchedulerGridHandle } from './WeeklySchedulerGrid';
import { WeeklySchedulerSettings } from './WeeklySchedulerSettings';
import { WeeklySchedulerGoogle } from './WeeklySchedulerGoogle';
import { Button, GoalPattern, IconButton, Label, SectionHeader, buttonClassName } from './ui';
import { formatTimeRange } from '../lib/format';
import { goalHours, goalPatterns, hoursCell, isoWeek, weekRangeLabel } from '../lib/schedule-view';
import type { GoalPatternName } from '../lib/ui';
import '../styles/weekly-scheduler.css';
const hours = (value: number) => `${String(Number(value.toFixed(2)))}h`;
const browserZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone;
// Dragging a goal or subgoal onto the grid places a one-hour block; resize it afterward.
const DRAG_MINUTES = 60;
// Subgoal select value that reveals the new-subgoal title input.
const NEW_STEP = '__new__';

/** The string, or undefined when it is missing or empty. */
const filled = (value: string | undefined) => (value === '' ? undefined : value);

/** A copy of the draft without a new-subgoal title. */
function withoutNewStep(draft: SessionDraft): SessionDraft {
  const next = { ...draft };
  delete next.newStepTitle;
  return next;
}

export function WeeklyScheduler() {
  const [weekDate, setWeekDate] = useState(() => mondayOf(zonedDate(new Date(), browserZone())));
  const [week, setWeek] = useState<SchedulerWeek | null>(null);
  const [selectedDay, setSelectedDay] = useState('');
  const [copiedItem, setCopiedItem] = useState<CopiedSessionItem | null>(null);
  const [draft, setDraftState] = useState<SessionDraft | null>(null);
  const [draftWeek, setDraftWeek] = useState<SchedulerWeek | null>(null);
  const [now, setNow] = useState(Date.now);
  const [healthRefresh, setHealthRefresh] = useState(0);
  const viewedWeek = useRef(weekDate);
  const mutationPending = useRef(false);
  const reading = useRef(true);
  // Set by a start field edit that the end-after-start rule has not seen yet. The rule runs when the
  // field is committed (blur or submit): typing a time key by key passes through complete values,
  // such as 11:00 on the way to 11:30, that must not move the end (issue #292).
  const startEdited = useRef(false);
  function setDraft(value: SessionDraft | null) {
    if (mutationPending.current) return;
    if (!value || !draft) startEdited.current = false;
    if (value && !draft) setDraftWeek(week);
    setDraftState(value);
    if (!value) {
      setDraftWeek(null);
      setConflicts([]);
    }
  }
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [googleOpen, setGoogleOpen] = useState(false);
  const [googleStatus, setGoogleStatus] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [conflicts, setConflicts] = useState<string[]>([]);
  const [saving, setSaving] = useState(false);
  const [loading, setLoading] = useState(true);
  const grid = useRef<SchedulerGridHandle>(null);
  const initialized = useRef(false);
  const loadSequence = useRef(0);
  // A newer load or mutation bumps the sequence, so an older load's response is dropped.
  const invalidateLoads = useCallback(() => {
    loadSequence.current++;
  }, []);
  // Switches to another week; the weekDate effect loads it.
  const showWeek = useCallback(
    (date: string) => {
      viewedWeek.current = date;
      invalidateLoads();
      setWeekDate(date);
      setWeek(null);
      reading.current = true;
      setLoading(true);
      setHealthRefresh(value => value + 1);
    },
    [invalidateLoads],
  );
  const dialog = useRef<HTMLDialogElement>(null);
  // A click on the modal's ::backdrop targets the dialog itself, outside its
  // box. Both the press and the release must land there, so a text selection
  // dragged out of the form doesn't discard the draft.
  const backdropPress = useRef(false);
  const onBackdrop = (event: MouseEvent<HTMLDialogElement>) => {
    if (event.target !== event.currentTarget) return false;
    const box = event.currentTarget.getBoundingClientRect();
    return (
      event.clientX < box.left || event.clientX > box.right || event.clientY < box.top || event.clientY > box.bottom
    );
  };
  // Fetches the viewed week. The caller shows the loading state first: load() does, and the
  // initial state and showWeek() already do for the weekDate effect.
  const fetchWeek = useCallback(
    async (clearError: boolean) => {
      const sequence = ++loadSequence.current;
      const requestedWeek = viewedWeek.current;
      reading.current = true;
      try {
        const data = weekSchema.parse(
          await schedulerRequest(`week?week=${requestedWeek}&timeZone=${encodeURIComponent(browserZone())}`),
        );
        if (sequence !== loadSequence.current || requestedWeek !== viewedWeek.current || data.week !== requestedWeek)
          return;
        setWeek(data);
        if (clearError) setError('');
        setSelectedDay(current => (current >= data.week && current <= addDays(data.week, 6) ? current : data.week));
        if (!initialized.current) {
          initialized.current = true;
          const today = zonedDate(new Date(), data.settings.timeZone);
          if (mondayOf(today) !== viewedWeek.current) showWeek(mondayOf(today));
          setSelectedDay(today);
        }
      } catch (e) {
        if (sequence === loadSequence.current)
          setError(e instanceof Error ? e.message : 'Could not load the schedule.');
      } finally {
        if (sequence === loadSequence.current) {
          reading.current = false;
          setLoading(false);
        }
      }
    },
    [showWeek],
  );
  const load = useCallback(
    (clearError = true) => {
      setLoading(true);
      setHealthRefresh(value => value + 1);
      return fetchWeek(clearError);
    },
    [fetchWeek],
  );
  function navigate(date: string) {
    if (date === viewedWeek.current) {
      void load();
      return;
    }
    showWeek(date);
  }
  useEffect(() => {
    void fetchWeek(true);
    return invalidateLoads;
  }, [fetchWeek, weekDate, invalidateLoads]);
  const drafting = draft !== null;
  useEffect(() => {
    if (drafting) dialog.current?.showModal();
    else dialog.current?.close();
  }, [drafting]);
  useEffect(() => {
    const refresh = () => {
      if (document.visibilityState === 'visible') {
        setNow(Date.now());
        void load();
      }
    };
    const timer = window.setInterval(refresh, 60000);
    window.addEventListener('focus', refresh);
    document.addEventListener('visibilitychange', refresh);
    return () => {
      clearInterval(timer);
      window.removeEventListener('focus', refresh);
      document.removeEventListener('visibilitychange', refresh);
    };
  }, [load]);
  const refreshWeek = useCallback(() => {
    void load();
  }, [load]);
  useEffect(() => {
    const boundaries = [week, draftWeek]
      .flatMap(
        value =>
          value?.sessions.flatMap(session =>
            session.plan ? [Date.parse(session.plan.start), Date.parse(session.plan.end)] : [],
          ) ?? [],
      )
      .filter(time => time > now);
    const delay = Math.max(1, Math.min(60000, ...boundaries.map(time => time - Date.now())));
    const timer = window.setTimeout(() => {
      if (document.visibilityState === 'visible') setNow(Date.now());
    }, delay);
    return () => {
      clearTimeout(timer);
    };
  }, [week, draftWeek, now]);
  async function mutate(value: Mutation, close = true): Promise<boolean> {
    if (mutationPending.current || reading.current) return false;
    mutationPending.current = true;
    loadSequence.current++;
    setSaving(true);
    setError('');
    setConflicts([]);
    setNotice('');
    try {
      const result = weekSchema.parse(await schedulerRequest('mutate', value));
      loadSequence.current++;
      if (result.week === viewedWeek.current) setWeek(result);
      if (close) {
        setDraftState(null);
        setDraftWeek(null);
      }
      setNotice('Saved.');
      return true;
    } catch (e) {
      loadSequence.current++;
      if (e instanceof SchedulerError && e.current) {
        if (e.current.week === viewedWeek.current) setWeek(e.current);
        if (e.current.week === value.week) setDraftWeek(e.current);
        setConflicts(e.conflictIds);
      }
      setError(`${e instanceof Error ? e.message : 'Save failed.'} Your draft is still available. Review and retry.`);
      return false;
    } finally {
      mutationPending.current = false;
      reading.current = false;
      setLoading(false);
      setSaving(false);
      if (value.week !== viewedWeek.current) void load(false);
    }
  }
  function edit(session: SchedulerSession) {
    if (!week || mutationPending.current || reading.current) return;
    const mode = editsAsPlan(session) ? 'plan' : 'actual';
    const interval =
      mode === 'plan'
        ? session.plan
        : session.actual?.status !== 'skipped' && session.actual
          ? session.actual
          : session.plan;
    if (!interval) {
      const rule = week.rules.find(rule => rule.id === session.ruleId);
      setDraft({
        ...create(session.assignment, session.date),
        id: session.id,
        ruleId: session.ruleId,
        start: rule?.localStart ?? '09:00',
        notes: session.notes,
        originalNotes: session.notes,
      });
      return;
    }
    const start = localFields(interval.start, week.settings.timeZone),
      end = localFields(interval.end, week.settings.timeZone);
    setDraft({
      id: session.id,
      ruleId: session.ruleId,
      assignment: session.assignment,
      date: mode === 'actual' && session.actual ? session.actual.date : session.date,
      startDate: start.date,
      start: start.time,
      endDate: end.date,
      end: end.time,
      originalStart: interval.start,
      originalEnd: interval.end,
      mode,
      repeat: false,
      scope: 'date',
      notes: session.notes,
      originalNotes: session.notes,
    });
  }
  function copySession(session: SchedulerSession) {
    if (!week || mutationPending.current || reading.current) return;
    setCopiedItem(copySessionItem(session, week));
    setNotice(`Copied ${session.assignment.title}. Choose a day and paste to set its time.`);
  }
  function pasteSession(date: string) {
    if (!week || !copiedItem || mutationPending.current || reading.current) return;
    setSelectedDay(date);
    setError('');
    setConflicts([]);
    setDraft(pasteSessionItem(copiedItem, week, date, new Date()));
  }
  function deleteSession(session: SchedulerSession) {
    if (!week || mutationPending.current || reading.current) return;
    if (session.ruleId) {
      if (
        !window.confirm(
          `Delete this and all future occurrences of ${session.assignment.title}? To delete only this date, open the session and use "Remove this session" with "This date" selected.`,
        )
      )
        return;
      void mutate({ revision: week.revision, week: week.week, action: 'cancel', id: session.id, scope: 'future' });
      return;
    }
    if (!window.confirm(`Delete this session for ${session.assignment.title}?`)) return;
    void mutate({ revision: week.revision, week: week.week, action: 'cancel', id: session.id });
  }
  function create(
    assignment: Assignment,
    date = selectedDay || weekDate,
    minute?: number,
    mode?: 'plan' | 'actual',
    durationMinutes = 60,
    // The caller's clock reading. Every caller that passes a minute without a mode (a
    // double-clicked gap) passes it too.
    at?: number,
  ): SessionDraft {
    if (minute === undefined && week && mode !== 'actual') {
      const slot = quickAddSlot(week, date, new Date(now), durationMinutes);
      if (slot.reason)
        return {
          assignment,
          date,
          startDate: date,
          start: '',
          endDate: date,
          end: '',
          mode: 'plan',
          repeat: false,
          scope: 'date',
          explanation: slot.reason,
        };
      const a = localFields(slot.start, week.settings.timeZone),
        b = localFields(slot.end, week.settings.timeZone);
      return {
        assignment,
        date,
        startDate: a.date,
        start: a.time,
        endDate: b.date,
        end: b.time,
        originalStart: slot.start,
        originalEnd: slot.end,
        mode: 'plan',
        repeat: false,
        scope: 'date',
      };
    }
    minute ??= 540;
    const startDate = addDays(date, Math.floor(minute / 1440));
    const start = clockLabel(minute).slice(0, 5);
    let resolvedMode = mode;
    if (!resolvedMode) {
      resolvedMode = 'plan';
      // A double-click gap on an already-past slot can never be a future plan;
      // default it to a recorded actual instead of letting the
      // server reject it outright, matching how editing an existing session
      // already switches to actual mode once it has started. `at` reuses the
      // caller's clock reading so it agrees with how the gap was cut at now.
      if (week && at !== undefined) {
        try {
          if (Date.parse(localInstant(startDate, start, week.settings.timeZone)) <= at) resolvedMode = 'actual';
        } catch {
          /* leave as plan; the editor surfaces the real error */
        }
      }
    }
    return {
      assignment,
      date,
      startDate,
      start,
      endDate: addDays(date, Math.floor((minute + durationMinutes) / 1440)),
      end: clockLabel(minute + durationMinutes).slice(0, 5),
      mode: resolvedMode,
      repeat: false,
      scope: 'date',
    };
  }
  // The draft with a pending start edit's end-after-start rule applied, shown in the editor too.
  function commitStart(value: SessionDraft, owner: SchedulerWeek) {
    if (!startEdited.current || mutationPending.current) return value;
    startEdited.current = false;
    const next = withEndAfterStart(value, owner);
    if (next !== value) setDraft(next);
    return next;
  }
  // at is the submit's clock reading.
  function saveDraft(value: SessionDraft, at: number) {
    if (!draftWeek || mutationPending.current || reading.current) return;
    try {
      const mutation = draftMutation(value, draftWeek);
      if (mutation.action === 'actual' && Date.parse(mutation.actual.end) > at)
        throw new Error('Actual work cannot end in the future.');
      void mutate(mutation);
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Check the session times.');
    }
  }
  // Drag/resize save immediately without opening the editor dialog - it would
  // otherwise flash open and shut on every successful move. Only surface the
  // dialog if the save actually fails, so the user can see and fix the draft.
  function attemptPlace(result: PlacementResult) {
    if (!week || mutationPending.current || reading.current) return;
    if (result.kind === 'invalid') {
      setError(result.message);
      return;
    }
    const proposal = result.draft;
    const owner = week;
    try {
      void mutate(draftMutation(proposal, week)).then(ok => {
        if (!ok) {
          setDraftState(proposal);
          setDraftWeek(current => (current?.week === owner.week ? current : owner));
        }
      });
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Check the session times.');
      setDraft(proposal);
    }
  }
  // A new draft for the first goal (or a non-goal entry when there are none) on a day; with a
  // minute it fills that slot, otherwise the first free slot. Shared by the ADD SESSION button,
  // each day's ＋ and double-clicking a gap.
  function addSession(date: string, minute?: number, durationMinutes?: number, at?: number) {
    if (!week) return;
    const next = create(
      week.goals[0]
        ? { goalId: week.goals[0].goal.id, title: week.goals[0].goal.title, color: week.goals[0].goal.color }
        : { title: '' },
      date,
      minute,
      undefined,
      durationMinutes,
      at,
    );
    // Past gaps open as actual work, which needs a goal; with none, there is nothing to record.
    if (next.mode === 'actual' && !next.assignment.goalId) {
      setNotice('Add a goal to record past work.');
      return;
    }
    if (minute !== undefined) setNotice('');
    setSelectedDay(date);
    setDraft(next);
  }
  function goToToday() {
    const today = zonedDate(new Date(), week?.settings.timeZone ?? browserZone());
    if (mondayOf(today) !== viewedWeek.current) navigate(mondayOf(today));
    setSelectedDay(today);
  }
  function warningTarget(week: SchedulerWeek, warning: string, index: number) {
    const occurrence = week.warnings.slice(0, index).filter(message => message === warning).length;
    return week.warningTargets.filter(target => target.message === warning).at(occurrence);
  }
  function openWarning(week: SchedulerWeek, target: SchedulerWeek['warningTargets'][number]) {
    if (target.date) setSelectedDay(target.date);
    const session = week.sessions.find(session => session.id === target.sessionId);
    if (session) edit(session);
    else if (target.goalId)
      document.getElementById(`scheduler-goal-${target.goalId}`)?.scrollIntoView({ block: 'nearest' });
    else setSettingsOpen(true);
  }
  const editorWeek = draftWeek;
  const busy = loading || saving;
  const activeSession = editorWeek?.sessions.find(s => s.id === draft?.id);
  // A started plan stays editable for this date; recurrence changes only reach forward from today.
  const planStarted =
    draft?.mode === 'plan' && Boolean(activeSession?.plan && Date.parse(activeSession.plan.start) <= now);
  const editorToday = editorWeek ? zonedDate(new Date(now), editorWeek.settings.timeZone) : '';
  const patterns = week ? goalPatterns(week) : new Map<string, GoalPatternName>();
  const editorZone = editorWeek?.settings.timeZone;
  return (
    <div className="weekly-scheduler" aria-busy={loading || saving}>
      <div className="scheduler-toolbar">
        <header className="scheduler-header">
          <div className="scheduler-title">
            <Label>Week {isoWeek(weekDate)}</Label>
            <h1 className="m-0 font-extralight !text-[40px] !leading-[0.9] md:!text-[52px]">
              <span className="scheduler-range-long">{weekRangeLabel(weekDate)}</span>
              <span className="scheduler-range-short">{weekRangeLabel(weekDate, true)}</span>
            </h1>
          </div>
          <div className="scheduler-nav">
            <IconButton
              label="Previous week"
              onClick={() => {
                navigate(addDays(weekDate, -7));
              }}
            >
              ←
            </IconButton>
            <IconButton
              label="Next week"
              onClick={() => {
                navigate(addDays(weekDate, 7));
              }}
            >
              →
            </IconButton>
          </div>
          <div className="scheduler-header-actions">
            <Button onClick={goToToday}>Today</Button>
            <Button
              disabled={busy}
              aria-expanded={settingsOpen}
              onClick={() => {
                setSettingsOpen(v => !v);
              }}
            >
              Rules
            </Button>
            <Button
              aria-expanded={googleOpen}
              onClick={() => {
                setGoogleOpen(v => !v);
              }}
            >
              Google sync
            </Button>
            <Button
              variant="primary"
              disabled={busy || !week}
              onClick={() => {
                addSession(selectedDay || weekDate);
              }}
            >
              Add session
            </Button>
          </div>
        </header>
        <div className="scheduler-meta">
          <Label as="p">
            {week ? `${week.settings.timeZone} · ` : ''}Drag blocks in 15-minute steps, or open one to edit
            {googleStatus ? ` · Google ${googleStatus}` : ''}
          </Label>
          <Button size="sm" onClick={() => void load()}>
            Refresh schedule
          </Button>
        </div>
      </div>
      <div aria-live="polite" className="scheduler-status">
        {notice}
        {loading && ' Loading schedule…'}
      </div>
      {/* When the dialog is open, its own copy below is what's actually visible -
        the native <dialog>'s ::backdrop sits above ordinary page content, so
        this one would otherwise be silently hidden behind it (e.g. a failed
        drag/resize save reopening the dialog via attemptPlace). */}
      {!draft && error && (
        <div role="alert" className="scheduler-error">
          {error}
          <Button size="sm" onClick={() => void load()}>
            Refresh schedule
          </Button>
        </div>
      )}
      <WeeklySchedulerGoogle
        open={googleOpen}
        setOpen={setGoogleOpen}
        onStatus={setGoogleStatus}
        refreshGeneration={healthRefresh}
        week={weekDate}
        refreshWeek={refreshWeek}
      />
      {week && settingsOpen && (
        <WeeklySchedulerSettings
          settings={week.settings}
          saving={busy}
          close={() => {
            setSettingsOpen(false);
          }}
          save={settings => {
            void mutate({ action: 'settings', settings, revision: week.revision, week: weekDate }, false).then(ok => {
              if (ok) setSettingsOpen(false);
            });
          }}
        />
      )}
      {week && (
        <div className="scheduler-workspace">
          <WeeklySchedulerGrid
            key={weekDate}
            ref={grid}
            busy={busy}
            now={now}
            week={week}
            patterns={patterns}
            selectedDay={selectedDay}
            conflicts={conflicts}
            selectDay={setSelectedDay}
            addSession={addSession}
            edit={edit}
            copySession={copySession}
            pasteSession={copiedItem ? pasteSession : undefined}
            deleteSession={deleteSession}
            place={attemptPlace}
          />
          <aside className="scheduler-goals" aria-label="Goal hours">
            <section className="scheduler-hours">
              <SectionHeader title="Goal hours" />
              {week.goals.length === 0 ? (
                <p className="scheduler-empty">
                  No goals apply this week. <a href="/timeline">Add or date a goal on the timeline.</a>
                </p>
              ) : (
                <table className="scheduler-hours-table">
                  <thead>
                    <tr>
                      <th scope="col">
                        <Label>Goal</Label>
                      </th>
                      <th scope="col">
                        <Label>Req</Label>
                      </th>
                      <th scope="col">
                        <Label>Plan</Label>
                      </th>
                      <th scope="col">
                        <Label>Δ</Label>
                      </th>
                    </tr>
                  </thead>
                  {week.goals.map(summary => {
                    const goal = summary.goal;
                    const assignment = { goalId: goal.id, title: goal.title, color: goal.color };
                    const row = goalHours(summary);
                    const openSteps = goal.steps.filter(step => !step.completed);
                    const details =
                      summary.requiredHours === null ||
                      summary.excessHours > 0 ||
                      goal.dependsOn.length > 0 ||
                      openSteps.length > 0;
                    return (
                      <tbody className="scheduler-goal" id={`scheduler-goal-${goal.id}`} key={goal.id}>
                        <tr>
                          <th scope="row">
                            <div className="scheduler-goal-name">
                              <GoalPattern variant="swatch" pattern={patterns.get(goal.id)} />
                              <button
                                disabled={busy}
                                className="scheduler-goal-title"
                                title={`Add or drag ${goal.title}`}
                                onPointerDown={e => grid.current?.beginAssignment(e, assignment, DRAG_MINUTES)}
                                onClick={() => {
                                  if (!grid.current?.consumeClick()) setDraft(create(assignment));
                                }}
                              >
                                {goal.title}
                                <span aria-hidden="true">＋</span>
                              </button>
                              <button
                                disabled={busy}
                                className="scheduler-touch-handle scheduler-goal-handle"
                                aria-label={`Drag ${goal.title}`}
                                onPointerDown={e => grid.current?.beginAssignment(e, assignment, DRAG_MINUTES)}
                              >
                                ⋮⋮
                              </button>
                            </div>
                            <span className="ui-label scheduler-goal-done">
                              {hours(summary.actualHours)} done · {hours(summary.remainingScheduledHours)} scheduled
                            </span>
                          </th>
                          <td
                            title={
                              summary.requiredHours === null
                                ? 'Hours not set'
                                : `Required ${hours(summary.requiredHours)}`
                            }
                          >
                            {hoursCell(row.required)}
                          </td>
                          <td title={`Planned ${hours(row.planned)}`}>{hoursCell(row.planned)}</td>
                          <td
                            className={row.short ? 'scheduler-shortfall' : undefined}
                            title={row.short ? `${hours(summary.uncoveredHours)} uncovered` : undefined}
                          >
                            {hoursCell(row.delta, true)}
                          </td>
                        </tr>
                        {details && (
                          <tr className="scheduler-goal-extra">
                            <td colSpan={4}>
                              {summary.requiredHours === null && (
                                <p>
                                  Hours not set. <a href="/timeline">Set a daily estimate</a>
                                </p>
                              )}
                              {summary.excessHours > 0 && <p>{hours(summary.excessHours)} extra coverage</p>}
                              {goal.dependsOn.length > 0 && (
                                <p>This goal has dependencies. Check their readiness on the timeline.</p>
                              )}
                              {openSteps.length > 0 && (
                                <details>
                                  <summary>Subgoals</summary>
                                  {openSteps.map(step => {
                                    const sub = {
                                      ...assignment,
                                      stepId: step.id,
                                      title: step.title,
                                      goalTitle: goal.title,
                                    };
                                    return (
                                      <div key={step.id} className="scheduler-step-row">
                                        <button
                                          disabled={busy}
                                          className="scheduler-step"
                                          onPointerDown={e => grid.current?.beginAssignment(e, sub, DRAG_MINUTES)}
                                          onClick={() => {
                                            if (!grid.current?.consumeClick()) setDraft(create(sub));
                                          }}
                                        >
                                          {step.title}
                                          {summary.unscheduledStepIds.includes(step.id) && <small>Unscheduled</small>}
                                        </button>
                                        <button
                                          disabled={busy}
                                          className="scheduler-touch-handle scheduler-step-handle"
                                          aria-label={`Drag ${step.title}`}
                                          onPointerDown={e => grid.current?.beginAssignment(e, sub, DRAG_MINUTES)}
                                        >
                                          ⋮⋮
                                        </button>
                                      </div>
                                    );
                                  })}
                                </details>
                              )}
                            </td>
                          </tr>
                        )}
                      </tbody>
                    );
                  })}
                </table>
              )}
              <Label as="p" className="scheduler-capacity">
                Capacity remaining {hoursCell(week.remainingCapacityHours)} h
              </Label>
              <div className="scheduler-goal-actions">
                <Button
                  size="sm"
                  disabled={busy}
                  onClick={() => {
                    setDraft(create({ title: '' }));
                  }}
                >
                  Add non-goal entry
                </Button>
                <Button
                  size="sm"
                  disabled={busy}
                  onClick={() => {
                    setDraft(
                      create(
                        week.goals[0]
                          ? {
                              goalId: week.goals[0].goal.id,
                              title: week.goals[0].goal.title,
                              color: week.goals[0].goal.color,
                            }
                          : { title: '' },
                        selectedDay,
                        540,
                        'actual',
                      ),
                    );
                  }}
                >
                  Log unplanned work
                </Button>
              </div>
            </section>
            {week.warnings.length > 0 && (
              <section className="scheduler-warnings">
                <SectionHeader title="Warnings" meta={week.warnings.length} />
                <ol>
                  {week.warnings.map((warning, index) => {
                    const target = warningTarget(week, warning, index);
                    return (
                      <li key={index}>
                        <span className="scheduler-warning-index">{index + 1} —</span>{' '}
                        {target ? (
                          <button
                            onClick={() => {
                              openWarning(week, target);
                            }}
                          >
                            {warning}
                          </button>
                        ) : (
                          warning
                        )}
                      </li>
                    );
                  })}
                </ol>
              </section>
            )}
          </aside>
        </div>
      )}
      <dialog
        ref={dialog}
        className="scheduler-editor-dialog"
        aria-label="Session editor"
        onCancel={event => {
          event.preventDefault();
          if (!saving) setDraft(null);
        }}
        onMouseDown={event => {
          backdropPress.current = onBackdrop(event);
        }}
        onClick={event => {
          if (backdropPress.current && onBackdrop(event) && !saving) setDraft(null);
          backdropPress.current = false;
        }}
      >
        {draft && editorWeek && (
          <form
            onSubmit={e => {
              e.preventDefault();
              saveDraft(commitStart(draft, editorWeek), Date.now());
            }}
          >
            <h2>
              {draft.mode === 'actual' ? 'Record actual work' : draft.id ? 'Edit planned session' : 'New session'}
            </h2>
            <Label as="p">Draft for week of {weekRangeLabel(editorWeek.week)}</Label>
            {draft.explanation && <p role="status">{draft.explanation}</p>}
            {error && (
              <div role="alert" className="scheduler-error">
                {error}
                <Button size="sm" onClick={() => void load()}>
                  Refresh schedule
                </Button>
              </div>
            )}
            {activeSession?.plan && draft.mode === 'actual' && (
              <p>
                Original plan:{' '}
                {formatTimeRange(activeSession.plan.start, activeSession.plan.end, { timeZone: editorZone })} (
                {localFields(activeSession.plan.start, editorWeek.settings.timeZone).offset} →{' '}
                {localFields(activeSession.plan.end, editorWeek.settings.timeZone).offset}). Actuals replace the
                assumption and preserve this plan.
              </p>
            )}
            <label>
              Assignment
              <select
                disabled={busy || Boolean(draft.id)}
                value={draft.assignment.goalId ?? ''}
                onChange={e => {
                  const goal = editorWeek.goals.find(s => s.goal.id === e.target.value)?.goal;
                  setDraft({
                    ...withoutNewStep(draft),
                    assignment: goal ? { goalId: goal.id, title: goal.title, color: goal.color } : { title: '' },
                  });
                }}
              >
                <option value="">Not a goal (e.g. lunch)</option>
                {editorWeek.goals.map(summary => (
                  <option key={summary.goal.id} value={summary.goal.id}>
                    {summary.goal.title}
                  </option>
                ))}
                {draft.assignment.goalId && !editorWeek.goals.some(s => s.goal.id === draft.assignment.goalId) && (
                  <option value={draft.assignment.goalId}>
                    {filled(draft.assignment.goalTitle) ?? draft.assignment.title} (historical)
                  </option>
                )}
              </select>
              <small className="scheduler-muted">
                Use for meals, breaks, appointments. Doesn't count toward goal hours.
              </small>
            </label>
            {!draft.assignment.goalId && (
              <label>
                Title
                <input
                  disabled={busy}
                  required
                  value={draft.assignment.title}
                  onChange={e => {
                    setDraft({ ...draft, assignment: { ...draft.assignment, title: e.target.value } });
                  }}
                />
              </label>
            )}
            {draft.assignment.goalId && (draft.mode === 'plan' || !draft.id) && (
              <label>
                Subgoal
                <select
                  disabled={busy}
                  value={draft.newStepTitle !== undefined ? NEW_STEP : (draft.assignment.stepId ?? '')}
                  onChange={e => {
                    const goal = editorWeek.goals.find(s => s.goal.id === draft.assignment.goalId)?.goal;
                    const step = goal?.steps.find(s => s.id === e.target.value);
                    if (goal)
                      setDraft({
                        ...withoutNewStep(draft),
                        ...(e.target.value === NEW_STEP ? { newStepTitle: draft.newStepTitle ?? '' } : {}),
                        assignment: {
                          goalId: goal.id,
                          stepId: step?.id,
                          title: filled(step?.title) ?? goal.title,
                          goalTitle: step ? goal.title : undefined,
                          color: goal.color,
                        },
                      });
                  }}
                >
                  <option value="">Goal itself</option>
                  {editorWeek.goals
                    .find(s => s.goal.id === draft.assignment.goalId)
                    ?.goal.steps.filter(s => !s.completed || s.id === draft.assignment.stepId)
                    .map(s => (
                      <option value={s.id} key={s.id}>
                        {s.title}
                      </option>
                    ))}
                  {(draft.newStepTitle !== undefined ||
                    editorWeek.goals.some(
                      s =>
                        s.goal.id === draft.assignment.goalId &&
                        s.goal.status !== 'done' &&
                        s.goal.status !== 'dropped',
                    )) &&
                    !(draft.mode === 'actual' && draft.id) && <option value={NEW_STEP}>+ New subgoal…</option>}
                </select>
              </label>
            )}
            {draft.newStepTitle !== undefined && draft.assignment.goalId && (
              <label>
                New subgoal title
                <input
                  disabled={busy}
                  required
                  maxLength={500}
                  value={draft.newStepTitle}
                  onChange={e => {
                    setDraft({ ...draft, newStepTitle: e.target.value });
                  }}
                />
                <small className="scheduler-muted">Added to the goal's subgoals when you save.</small>
              </label>
            )}
            <div className="scheduler-editor-fields">
              <label>
                Scheduling date
                <input
                  disabled={busy}
                  required
                  type="date"
                  value={draft.date}
                  onChange={e => {
                    startEdited.current = true;
                    setDraft(withSchedulingDate(draft, e.target.value));
                  }}
                  onBlur={() => {
                    commitStart(draft, editorWeek);
                  }}
                />
              </label>
              <label>
                Start date
                <input
                  disabled={busy}
                  required
                  type="date"
                  value={draft.startDate ?? draft.date}
                  onChange={e => {
                    startEdited.current = true;
                    setDraft({ ...draft, startDate: e.target.value });
                  }}
                  onBlur={() => {
                    commitStart(draft, editorWeek);
                  }}
                />
              </label>
              <label>
                Start time
                <input
                  disabled={busy}
                  required
                  type="time"
                  step="60"
                  value={draft.start}
                  onChange={e => {
                    startEdited.current = true;
                    setDraft({ ...draft, start: e.target.value });
                  }}
                  onBlur={() => {
                    commitStart(draft, editorWeek);
                  }}
                />
              </label>
              <label>
                End date
                <input
                  disabled={busy}
                  required
                  type="date"
                  value={draft.endDate}
                  onChange={e => {
                    setDraft({ ...draft, endDate: e.target.value });
                  }}
                />
              </label>
              <label>
                End time
                <input
                  disabled={busy}
                  required
                  type="time"
                  step="60"
                  value={draft.end}
                  onChange={e => {
                    setDraft({ ...draft, end: e.target.value });
                  }}
                />
              </label>
            </div>
            <p className="scheduler-muted">
              Times use {editorWeek.settings.timeZone}. Overnight work belongs to its scheduling date. Repeated clock
              times use the earlier occurrence.
              {(() => {
                try {
                  return ` Start offset: ${localFields(draft.originalStart && localFields(draft.originalStart, editorWeek.settings.timeZone).date === (draft.startDate ?? draft.date) && localFields(draft.originalStart, editorWeek.settings.timeZone).time === draft.start ? draft.originalStart : localInstant(draft.startDate ?? draft.date, draft.start, editorWeek.settings.timeZone), editorWeek.settings.timeZone).offset}.`;
                } catch {
                  return '';
                }
              })()}
            </p>
            <label>
              Notes
              <textarea
                disabled={busy}
                rows={3}
                maxLength={NOTES_MAX_LENGTH}
                value={draft.notes ?? ''}
                onChange={e => {
                  setDraft({ ...draft, notes: e.target.value });
                }}
              />
              {(draft.repeat || draft.ruleId) && (
                <small className="scheduler-muted">Saved on this date only, not on other occurrences.</small>
              )}
            </label>
            {draft.mode === 'plan' &&
              (draft.ruleId
                ? !planStarted && (
                    <label>
                      Apply change to
                      <select
                        disabled={busy}
                        value={draft.scope}
                        onChange={e => {
                          setDraft({ ...draft, scope: e.target.value === 'future' ? 'future' : 'date' });
                        }}
                      >
                        <option value="date">This date</option>
                        <option value="future">This and future occurrences</option>
                      </select>
                    </label>
                  )
                : !draft.id && (
                    <label className="scheduler-check">
                      <input
                        disabled={busy}
                        type="checkbox"
                        checked={draft.repeat}
                        onChange={e => {
                          setDraft({ ...draft, repeat: e.target.checked });
                        }}
                      />
                      Repeat weekly from this date
                    </label>
                  ))}
            {draft.mode === 'actual' && draft.id && (
              <p>
                Actual work is assigned to{' '}
                {draft.assignment.goalTitle
                  ? `${draft.assignment.goalTitle} / ${draft.assignment.title}`
                  : draft.assignment.title}
                .
              </p>
            )}
            {draft.mode === 'actual' && !draft.assignment.goalId && (
              <p role="alert">Actual work must be assigned to a goal.</p>
            )}
            <div className="scheduler-actions">
              <button
                type="submit"
                className={buttonClassName({ variant: 'primary' })}
                disabled={busy || (draft.mode === 'actual' && !draft.assignment.goalId)}
              >
                {saving ? 'Saving…' : 'Save session'}
              </button>
              <Button
                disabled={busy}
                onClick={() => {
                  setDraft(null);
                  setConflicts([]);
                }}
              >
                Discard draft
              </Button>
              {planStarted && activeSession?.assignment.goalId && (
                <Button
                  disabled={busy}
                  onClick={() => {
                    setDraft({
                      ...withoutNewStep(draft),
                      assignment: activeSession.assignment,
                      mode: 'actual',
                      repeat: false,
                    });
                  }}
                >
                  Record actual work
                </Button>
              )}
              {draft.id &&
                draft.mode === 'plan' &&
                activeSession?.plan &&
                activeSession.assignment.goalId &&
                (activeSession.actual ? (
                  <Button
                    disabled={busy}
                    onClick={() => {
                      if (draft.id)
                        void mutate({
                          revision: editorWeek.revision,
                          week: editorWeek.week,
                          action: 'clearActual',
                          ...notesChange(draft),
                          id: draft.id,
                        });
                    }}
                  >
                    {activeSession.actual.status === 'skipped' ? 'Undo skip' : 'Undo check-off'}
                  </Button>
                ) : (
                  <>
                    <Button
                      disabled={busy || activeSession.date > editorToday}
                      title={activeSession.date > editorToday ? 'Available from the scheduled date' : undefined}
                      onClick={() => {
                        if (draft.id && activeSession.plan)
                          void mutate({
                            revision: editorWeek.revision,
                            week: editorWeek.week,
                            action: 'actual',
                            id: draft.id,
                            actual: { ...activeSession.plan, date: activeSession.date, status: 'assumed' },
                            ...notesChange(draft),
                          });
                      }}
                    >
                      Mark done
                    </Button>
                    <Button
                      disabled={busy}
                      onClick={() => {
                        if (draft.id && activeSession.plan)
                          void mutate({
                            revision: editorWeek.revision,
                            week: editorWeek.week,
                            action: 'actual',
                            id: draft.id,
                            actual: { ...activeSession.plan, date: activeSession.date, status: 'skipped' },
                            ...notesChange(draft),
                          });
                      }}
                    >
                      Mark skipped
                    </Button>
                  </>
                ))}
              {draft.id && (draft.mode === 'plan' || !activeSession?.plan) && (
                <Button
                  variant="danger"
                  disabled={busy}
                  onClick={() => {
                    if (draft.id)
                      void mutate({
                        revision: editorWeek.revision,
                        week: editorWeek.week,
                        action: 'cancel',
                        id: draft.id,
                        ...(draft.ruleId ? { scope: draft.scope } : {}),
                      });
                  }}
                >
                  Remove this session
                </Button>
              )}
              {draft.id && draft.mode === 'actual' && activeSession?.plan && (
                <>
                  <Button
                    disabled={busy}
                    onClick={() => {
                      if (draft.id && activeSession.plan)
                        void mutate({
                          revision: editorWeek.revision,
                          week: editorWeek.week,
                          action: 'actual',
                          id: draft.id,
                          actual: { ...activeSession.plan, date: activeSession.date, status: 'skipped' },
                          ...notesChange(draft),
                        });
                    }}
                  >
                    Mark skipped
                  </Button>
                  <Button
                    disabled={busy || activeSession.date > editorToday}
                    title={activeSession.date > editorToday ? 'Available from the scheduled date' : undefined}
                    onClick={() => {
                      if (draft.id && activeSession.plan)
                        void mutate({
                          revision: editorWeek.revision,
                          week: editorWeek.week,
                          action: 'actual',
                          id: draft.id,
                          actual: { ...activeSession.plan, date: activeSession.date, status: 'assumed' },
                          ...notesChange(draft),
                        });
                    }}
                  >
                    Restore as planned
                  </Button>
                </>
              )}
            </div>
          </form>
        )}
      </dialog>
    </div>
  );
}
