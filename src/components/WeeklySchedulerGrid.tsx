import { forwardRef, useEffect, useImperativeHandle, useRef, useState, type PointerEvent } from 'react';
import {
  canRemove,
  displayAxis,
  gapAt,
  intervalGeometry,
  displayClock,
  localFields,
  minuteOf,
  snapMinutes,
  zonedDate,
  type Assignment,
  type SchedulerSession,
  type SchedulerWeek,
} from '../lib/scheduler';
import { formatTime, formatTimeRange, formatWeekdayDate } from '../lib/format';
import { blockState, dayParts } from '../lib/schedule-view';
import type { GoalPatternName } from '../lib/ui';
import { Button, GoalPattern, NowLine } from './ui';
import { NoteIcon } from './ui/icons';
import { proposePlacement, type PlacementResult } from '../lib/scheduler-placement';

type DragItem =
  | { kind: 'assignment'; assignment: Assignment; durationMinutes: number }
  | { kind: 'session'; session: SchedulerSession };
interface Gesture {
  pointerId: number;
  source: HTMLElement;
  startX: number;
  startY: number;
  moved: boolean;
  item: DragItem | { kind: 'resize'; session: SchedulerSession; edge: 'start' | 'end' };
  grabOffsetMinutes: number;
  proposal: PlacementResult | null;
  stop: () => void;
}
interface Preview {
  date: string;
  top: number;
  height: number;
  start: string;
  end: string;
  label: string;
  duration: number;
  result: PlacementResult;
}
export interface SchedulerGridHandle {
  beginAssignment: (event: PointerEvent<HTMLElement>, assignment: Assignment, durationMinutes: number) => void;
  consumeClick: () => boolean;
}
interface Props {
  busy: boolean;
  now: number;
  week: SchedulerWeek;
  patterns: Map<string, GoalPatternName>;
  selectedDay: string;
  conflicts: string[];
  selectDay: (date: string) => void;
  addSession: (date: string, minute?: number, durationMinutes?: number, at?: number) => void;
  edit: (session: SchedulerSession) => void;
  deleteSession: (session: SchedulerSession) => void;
  copySession: (session: SchedulerSession) => void;
  pasteSession?: ((date: string) => void) | undefined;
  place: (result: PlacementResult) => void;
}
const intervalMinutes = (time: string) => Number(time.slice(0, 2)) * 60 + Number(time.slice(3));
const dayName = (date: string) => formatWeekdayDate(date);
const activeInterval = (session: SchedulerSession) =>
  session.actual && session.actual.status !== 'skipped' ? session.actual : session.plan;

function displayLanes(sessions: SchedulerSession[], date: string, zone: string) {
  const entries = sessions
    .filter(session => session.state !== 'canceled' && (session.actual?.date ?? session.date) === date)
    .map(session => {
      const interval = activeInterval(session);
      return { id: session.id, ...(interval ? intervalGeometry(interval, date, zone) : { top: 0, height: 60 }) };
    })
    .sort((a, b) => a.top - b.top);
  const lanes: { top: number; end: number }[][] = [];
  const assigned = new Map<string, number>();
  for (const entry of entries) {
    const end = entry.top + entry.height;
    const index = lanes.findIndex(items => items.every(item => item.end <= entry.top || item.top >= end));
    const found = index < 0 ? undefined : lanes.at(index);
    const items = found ?? [];
    const lane = found ? index : lanes.push(items) - 1;
    items.push({ top: entry.top, end });
    assigned.set(entry.id, lane);
  }
  return { assigned, count: Math.max(1, lanes.length) };
}

/** The string, or undefined when it is missing or empty. */
const filled = (value: string | undefined) => (value === '' ? undefined : value);

export const WeeklySchedulerGrid = forwardRef<SchedulerGridHandle, Props>(function WeeklySchedulerGrid(
  {
    busy,
    now,
    week,
    patterns,
    selectedDay,
    conflicts,
    selectDay,
    addSession,
    edit,
    copySession,
    pasteSession,
    deleteSession,
    place,
  },
  ref,
) {
  const gesture = useRef<Gesture | null>(null);
  const suppressClick = useRef(false);
  const [preview, setPreview] = useState<Preview | null>(null);
  const [outside, setOutside] = useState<{ x: number; y: number } | null>(null);
  const { start: axisStart, end: axisEnd } = displayAxis(week);
  const height = axisEnd - axisStart;

  function clearGesture() {
    const current = gesture.current;
    if (!current) return;
    gesture.current = null;
    current.stop();
    if (current.source.hasPointerCapture(current.pointerId)) current.source.releasePointerCapture(current.pointerId);
    setPreview(null);
    setOutside(null);
  }
  useEffect(
    () => () => {
      clearGesture();
    },
    [week.week],
  );

  useEffect(() => {
    if (busy) clearGesture();
  }, [busy]);

  function begin(event: PointerEvent<HTMLElement>, item: Gesture['item']) {
    if (
      busy ||
      event.button !== 0 ||
      gesture.current ||
      (event.pointerType === 'touch' &&
        !event.currentTarget.classList.contains('scheduler-touch-handle') &&
        !event.currentTarget.classList.contains('scheduler-edge'))
    )
      return;
    const source = event.currentTarget;
    const block = source.closest<HTMLElement>('.scheduler-block');
    const grabOffsetMinutes =
      item.kind === 'session' && block ? snapMinutes(event.clientY - block.getBoundingClientRect().top) : 0;
    const current: Gesture = {
      item,
      source,
      pointerId: event.pointerId,
      startX: event.clientX,
      startY: event.clientY,
      moved: false,
      grabOffsetMinutes,
      proposal: null,
      stop: () => {
        /* Replaced below once the gesture listens for pointer events. */
      },
    };
    gesture.current = current;
    source.setPointerCapture(event.pointerId);
    let frame = 0;
    let lastX = event.clientX,
      lastY = event.clientY;
    const proposalAt = (x: number, y: number) => {
      const dayEl = document.elementFromPoint(x, y)?.closest<HTMLElement>('[data-scheduler-date]');
      let date = dayEl?.dataset.schedulerDate;
      if (!dayEl || !date) {
        current.proposal = null;
        setPreview(null);
        setOutside({ x, y });
        return null;
      }
      setOutside(null);
      let top: number;
      let duration: number;
      let result: PlacementResult;
      if (item.kind === 'resize') {
        const interval = activeInterval(item.session);
        if (!interval) {
          current.proposal = null;
          return null;
        }
        const deltaMinutes = snapMinutes(y - current.startY);
        result = proposePlacement(
          { kind: 'resize', session: item.session, edge: item.edge, deltaMinutes },
          week,
          new Date(),
        );
        const startMinute = minuteOf(
          interval.start,
          item.session.actual?.date ?? item.session.date,
          week.settings.timeZone,
        );
        const oldDuration = (Date.parse(interval.end) - Date.parse(interval.start)) / 60000;
        top = startMinute + (item.edge === 'start' ? deltaMinutes : 0) - axisStart;
        duration = oldDuration + (item.edge === 'start' ? -deltaMinutes : deltaMinutes);
        date = item.session.actual?.date ?? item.session.date;
      } else {
        const startMinute = snapMinutes(y - dayEl.getBoundingClientRect().top + axisStart - current.grabOffsetMinutes);
        result =
          item.kind === 'assignment'
            ? proposePlacement(
                {
                  kind: 'assignment',
                  assignment: item.assignment,
                  targetDate: date,
                  startMinute,
                  durationMinutes: item.durationMinutes,
                },
                week,
                new Date(),
              )
            : proposePlacement(
                { kind: 'move', session: item.session, targetDate: date, startMinute },
                week,
                new Date(),
              );
        top = startMinute - axisStart;
        const interval = item.kind === 'session' ? activeInterval(item.session) : null;
        duration =
          item.kind === 'assignment'
            ? item.durationMinutes
            : interval
              ? (Date.parse(interval.end) - Date.parse(interval.start)) / 60000
              : 60;
      }
      let startLabel = displayClock(top + axisStart);
      let endLabel = displayClock(top + axisStart + duration);
      let label = `${startLabel} – ${endLabel}`;
      if (result.kind === 'valid') {
        label = formatTimeRange(result.start, result.end, { timeZone: week.settings.timeZone });
        const start = localFields(result.start, week.settings.timeZone);
        const end = localFields(result.end, week.settings.timeZone);
        startLabel = start.time;
        endLabel = end.time;
        top = minuteOf(result.start, date, week.settings.timeZone) - axisStart;
        duration = (Date.parse(result.end) - Date.parse(result.start)) / 60000;
      }
      setPreview({
        date,
        top,
        height: Math.max(1, duration),
        start: startLabel,
        end: endLabel,
        label,
        duration,
        result,
      });
      current.proposal = result;
      return result;
    };
    const autoScroll = () => {
      if (gesture.current !== current) return;
      const edge = 60;
      const speed =
        lastY < edge
          ? -Math.min(22, (edge - lastY) / 3)
          : lastY > innerHeight - edge
            ? Math.min(22, (lastY - innerHeight + edge) / 3)
            : 0;
      if (speed) {
        // The page sets scroll-behavior: smooth. A smooth step would still be moving when
        // proposalAt reads the layout and would keep the page drifting after the pointer
        // leaves the edge, so each frame scrolls instantly.
        window.scrollBy({ top: speed, behavior: 'instant' });
        proposalAt(lastX, lastY);
      }
      frame = requestAnimationFrame(autoScroll);
    };
    const move = (pointer: globalThis.PointerEvent) => {
      if (pointer.pointerId !== current.pointerId || gesture.current !== current) return;
      lastX = pointer.clientX;
      lastY = pointer.clientY;
      if (!current.moved && Math.hypot(lastX - current.startX, lastY - current.startY) < 4) return;
      current.moved = true;
      proposalAt(lastX, lastY);
    };
    const up = (pointer: globalThis.PointerEvent) => {
      if (pointer.pointerId !== current.pointerId || gesture.current !== current) return;
      const moved = current.moved;
      const result = moved
        ? pointer.pointerType === 'touch'
          ? current.proposal
          : proposalAt(pointer.clientX, pointer.clientY)
        : null;
      suppressClick.current = moved && !current.source.classList.contains('scheduler-touch-handle');
      clearGesture();
      if (result) place(result);
    };
    const cancel = (pointer: globalThis.PointerEvent) => {
      if (pointer.pointerId === current.pointerId) clearGesture();
    };
    const keydown = (key: KeyboardEvent) => {
      if (key.key === 'Escape') {
        suppressClick.current = !current.source.classList.contains('scheduler-touch-handle');
        clearGesture();
      }
    };
    const lost = () => {
      if (gesture.current === current) clearGesture();
    };
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', up);
    window.addEventListener('pointercancel', cancel);
    window.addEventListener('keydown', keydown);
    source.addEventListener('lostpointercapture', lost);
    current.stop = () => {
      cancelAnimationFrame(frame);
      window.removeEventListener('pointermove', move);
      window.removeEventListener('pointerup', up);
      window.removeEventListener('pointercancel', cancel);
      window.removeEventListener('keydown', keydown);
      source.removeEventListener('lostpointercapture', lost);
    };
    frame = requestAnimationFrame(autoScroll);
  }
  const handle: SchedulerGridHandle = {
    beginAssignment: (event, assignment, durationMinutes) => {
      begin(event, { kind: 'assignment', assignment, durationMinutes });
    },
    consumeClick: () => {
      const value = suppressClick.current;
      suppressClick.current = false;
      return value;
    },
  };
  useImperativeHandle(ref, () => handle);
  const zone = week.settings.timeZone;
  const today = zonedDate(new Date(now), zone);
  const nowMinute = week.days.some(day => day.date === today)
    ? minuteOf(new Date(now).toISOString(), today, zone)
    : null;
  const showNow = nowMinute !== null && nowMinute >= axisStart && nowMinute <= axisEnd;
  return (
    <div className="scheduler-calendar">
      <div className="scheduler-day-picker" role="group" aria-label="Selected day">
        {week.days.map(day => {
          const { dow, num } = dayParts(day.date);
          return (
            <button
              key={day.date}
              type="button"
              aria-pressed={day.date === selectedDay}
              aria-current={day.date === today ? 'date' : undefined}
              aria-label={dayName(day.date)}
              onClick={() => {
                selectDay(day.date);
              }}
            >
              <span>{dow}</span>
              <span>{num}</span>
            </button>
          );
        })}
      </div>
      {pasteSession && (
        <div className="scheduler-actions scheduler-paste">
          <Button
            size="sm"
            disabled={busy}
            onClick={() => {
              pasteSession(selectedDay);
            }}
          >
            Paste onto {dayName(selectedDay)}
          </Button>
          <span>Choose a day, then set the copy’s time in the editor.</span>
        </div>
      )}
      <div className="scheduler-grid">
        <div className="scheduler-axis">
          <div className="scheduler-day-heading" aria-hidden="true" />
          <div style={{ height }}>
            {Array.from({ length: Math.ceil(height / 60) }, (_, index) => (
              <span style={{ top: index * 60 }} key={index}>
                {displayClock(axisStart + index * 60, true)}
              </span>
            ))}
          </div>
        </div>
        {week.days.map(day => {
          const startMinute = intervalMinutes(day.interval.start),
            endMinute = intervalMinutes(day.interval.end) + (day.interval.nextDay ? 1440 : 0);
          const lanes = displayLanes(week.sessions, day.date, week.settings.timeZone);
          const shown = preview?.date === day.date ? preview : null;
          const { dow, num } = dayParts(day.date);
          return (
            <section
              className={`scheduler-day ${day.date === selectedDay ? 'is-selected' : ''} ${day.date === today ? 'is-today' : ''}`}
              key={day.date}
              aria-label={dayName(day.date)}
            >
              <div className="scheduler-day-heading">
                <strong>
                  <button
                    disabled={busy}
                    aria-label={`Select ${day.date}`}
                    aria-pressed={day.date === selectedDay}
                    onClick={() => {
                      selectDay(day.date);
                    }}
                  >
                    {dow} {num}
                  </button>
                </strong>
                <button
                  disabled={busy}
                  aria-label={`Add session on ${day.date}`}
                  title="Add session"
                  onClick={() => {
                    addSession(day.date);
                  }}
                >
                  ＋
                </button>
              </div>
              {/* Double-click is a pointer shortcut; the Add session button above does the same from the keyboard. */}
              <div
                role="presentation"
                className="scheduler-day-body"
                data-scheduler-date={day.date}
                style={{ height }}
                onDoubleClick={event => {
                  // Double-clicking empty space drafts an entry that fills the gap; double-clicks on session or busy blocks are ignored.
                  if (busy || (event.target as HTMLElement).closest('.scheduler-block')) return;
                  // One clock reading decides both the cut at now and whether the draft is a plan or actual work.
                  const clicked = new Date();
                  const gap = gapAt(
                    week,
                    day.date,
                    event.clientY - event.currentTarget.getBoundingClientRect().top + axisStart,
                    clicked,
                  );
                  if (gap) addSession(day.date, gap.start, gap.end - gap.start, clicked.getTime());
                }}
              >
                {!day.valid && (
                  <p className="scheduler-invalid-day" role="status">
                    {day.reason}
                  </p>
                )}
                <div className="scheduler-unavailable" style={{ top: 0, height: startMinute - axisStart }} />
                <div
                  className="scheduler-unavailable"
                  style={{ top: endMinute - axisStart, height: axisEnd - endMinute }}
                />
                {week.busy.map(busy => {
                  const start = Math.max(axisStart, minuteOf(busy.start, day.date, week.settings.timeZone)),
                    end = Math.min(axisEnd, minuteOf(busy.end, day.date, week.settings.timeZone));
                  return end > start ? (
                    <div
                      className={`scheduler-block scheduler-busy ${conflicts.includes(busy.id) ? 'scheduler-conflict' : ''}`}
                      key={busy.id}
                      style={{ top: start - axisStart, height: end - start }}
                    >
                      <strong>{busy.title || 'Google busy'}</strong>
                      <small>
                        Google busy · {displayClock(start)} – {displayClock(end)}
                      </small>
                    </div>
                  ) : null;
                })}
                {week.sessions
                  .filter(
                    session =>
                      (filled(session.actual?.date) ?? session.date) === day.date && session.state !== 'canceled',
                  )
                  .map(session => {
                    const interval = activeInterval(session);
                    const top = interval ? minuteOf(interval.start, day.date, week.settings.timeZone) : startMinute;
                    const duration = interval
                      ? intervalGeometry(interval, day.date, week.settings.timeZone).height
                      : 60;
                    const end = interval ? minuteOf(interval.end, day.date, week.settings.timeZone) : top + 60;
                    const offsets = interval
                      ? `${localFields(interval.start, week.settings.timeZone).offset}–${localFields(interval.end, week.settings.timeZone).offset}`
                      : '';
                    const lane = lanes.assigned.get(session.id) ?? 0;
                    const canDelete = canRemove(session);
                    const state = blockState(session);
                    const goalId = session.assignment.goalId;
                    return (
                      <div
                        className={`scheduler-block ${goalId ? 'scheduler-work' : 'scheduler-fixed'} scheduler-block--${state} ${session.attention || conflicts.includes(session.id) ? 'scheduler-conflict' : ''} ${state === 'skipped' ? 'scheduler-skipped' : ''} ${duration < 30 ? 'scheduler-short' : ''} ${duration < 3 ? 'scheduler-micro' : ''}`}
                        key={session.id}
                        data-session-id={session.id}
                        data-duration-minutes={duration}
                        title={`${session.assignment.title} · ${displayClock(top)} – ${displayClock(end)} · ${String(duration)} min · ${offsets}`}
                        style={{
                          left: `calc(${String((lane * 100) / lanes.count)}% + 3px)`,
                          right: `calc(${String(((lanes.count - lane - 1) * 100) / lanes.count)}% + 3px)`,
                          top: top - axisStart,
                          height: Math.max(1, duration),
                        }}
                      >
                        {goalId && <GoalPattern pattern={patterns.get(goalId) ?? 'outline'} />}
                        <button
                          disabled={busy}
                          className="scheduler-block-main"
                          onPointerDown={
                            interval
                              ? event => {
                                  begin(event, { kind: 'session', session });
                                }
                              : undefined
                          }
                          onClick={() => {
                            if (!handle.consumeClick()) edit(session);
                          }}
                        >
                          <strong>
                            {session.notes && <NoteIcon size={10} className="scheduler-note-icon" />}
                            {session.assignment.title}
                            {session.notes && <span className="ui-sr-only"> · Has notes</span>}
                          </strong>
                          {session.assignment.goalTitle &&
                            session.assignment.goalTitle !== session.assignment.title && (
                              <small>{session.assignment.goalTitle}</small>
                            )}
                          <small className="scheduler-block-time">
                            {displayClock(top, true)} – {displayClock(end, true)}
                            <span className="ui-sr-only">
                              {' '}
                              · {duration} min · {offsets}
                            </span>
                          </small>
                          <small className={session.attention || state === 'skipped' ? undefined : 'ui-sr-only'}>
                            {filled(session.attention) ??
                              (session.actual ? `${session.actual.status} actual` : goalId ? 'Planned' : 'Non-goal')}
                            {session.ruleId ? ' · Weekly' : ''}
                          </small>
                          {session.actual?.outsideTimeline && <small>Outside original timeline</small>}
                        </button>
                        <div className="scheduler-block-actions">
                          <button
                            disabled={busy}
                            className="scheduler-icon-btn"
                            aria-label={`Copy ${session.assignment.title}`}
                            title="Copy session"
                            onClick={() => {
                              copySession(session);
                            }}
                          >
                            ⧉
                          </button>
                          {canDelete && (
                            <button
                              disabled={busy}
                              className="scheduler-icon-btn"
                              aria-label={`Delete ${session.assignment.title}`}
                              title="Delete session"
                              onClick={() => {
                                deleteSession(session);
                              }}
                            >
                              ×
                            </button>
                          )}
                        </div>
                        {interval && (
                          <>
                            <button
                              disabled={busy}
                              className="scheduler-edge scheduler-edge-top"
                              aria-label={`Change start time of ${session.assignment.title}`}
                              onPointerDown={event => {
                                event.preventDefault();
                                event.stopPropagation();
                                begin(event, { kind: 'resize', session, edge: 'start' });
                              }}
                              onClick={() => {
                                if (!handle.consumeClick()) edit(session);
                              }}
                            />
                            <button
                              disabled={busy}
                              className="scheduler-edge scheduler-edge-bottom"
                              aria-label={`Change end time of ${session.assignment.title}`}
                              onPointerDown={event => {
                                event.preventDefault();
                                event.stopPropagation();
                                begin(event, { kind: 'resize', session, edge: 'end' });
                              }}
                              onClick={() => {
                                if (!handle.consumeClick()) edit(session);
                              }}
                            />
                            <button
                              disabled={busy}
                              className="scheduler-touch-handle scheduler-block-handle"
                              aria-label={`Drag ${session.assignment.title}`}
                              onPointerDown={event => {
                                event.preventDefault();
                                event.stopPropagation();
                                begin(event, { kind: 'session', session });
                              }}
                            >
                              ⋮⋮
                            </button>
                          </>
                        )}
                      </div>
                    );
                  })}
                {showNow && day.date === today && (
                  <NowLine
                    className="scheduler-now"
                    time={new Date(now)}
                    timeZone={zone}
                    style={{ top: nowMinute - axisStart }}
                  />
                )}
                {shown && (
                  <div
                    className={`scheduler-drop-preview ${shown.result.kind === 'invalid' ? 'is-invalid' : shown.result.conflictIds.length ? 'is-conflicting' : 'is-valid'}`}
                    data-date={shown.date}
                    data-start={shown.start}
                    data-end={shown.end}
                    data-duration-minutes={shown.duration}
                    style={{ top: shown.top, height: shown.height }}
                    role="status"
                  >
                    <div className="scheduler-preview-label">
                      <strong>
                        {dayName(shown.date)} · {shown.label}
                      </strong>
                      <span>
                        {shown.duration} min ·{' '}
                        {shown.result.kind === 'invalid'
                          ? shown.result.message
                          : shown.result.conflictIds.length
                            ? `Overlaps ${String(shown.result.conflictIds.length)} known reservation(s). Save will be checked again.`
                            : 'Ready to place. Save will be checked again.'}
                      </span>
                    </div>
                  </div>
                )}
              </div>
            </section>
          );
        })}
      </div>
      <div className="scheduler-short-details" aria-label="Short session details">
        {week.sessions
          .filter(session => session.state !== 'canceled')
          .map(session => {
            const interval = activeInterval(session);
            if (!interval) return null;
            const duration = (Date.parse(interval.end) - Date.parse(interval.start)) / 60000;
            if (duration >= 30) return null;
            const start = localFields(interval.start, week.settings.timeZone),
              end = localFields(interval.end, week.settings.timeZone);
            const canDelete = canRemove(session);
            return (
              <div key={session.id}>
                <span>
                  {session.assignment.title} · {dayName(session.actual?.date ?? session.date)} ·{' '}
                  {formatTime(interval.start, { timeZone: zone })} {start.offset} –{' '}
                  {formatTime(interval.end, { timeZone: zone })} {end.offset} · {duration} min ·{' '}
                  {session.actual ? `${session.actual.status} actual` : 'Planned'}
                </span>
                <Button
                  size="sm"
                  disabled={busy}
                  onClick={() => {
                    copySession(session);
                  }}
                  aria-label={`Copy ${session.assignment.title}`}
                >
                  Copy
                </Button>
                <Button
                  size="sm"
                  disabled={busy}
                  onClick={() => {
                    edit(session);
                  }}
                  aria-label={`Edit ${session.assignment.title}`}
                >
                  Edit
                </Button>
                {canDelete && (
                  <Button
                    size="sm"
                    variant="danger"
                    disabled={busy}
                    onClick={() => {
                      deleteSession(session);
                    }}
                    aria-label={`Delete ${session.assignment.title}`}
                  >
                    Delete
                  </Button>
                )}
              </div>
            );
          })}
      </div>
      {outside && (
        <div className="scheduler-preview-outside" style={{ left: outside.x, top: outside.y }} role="status">
          Place inside a scheduling day.
        </div>
      )}
    </div>
  );
});
