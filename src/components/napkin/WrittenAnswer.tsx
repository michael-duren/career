import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import { Button, Label } from '../ui';
import type { CapacitySketch as CapacitySketchVisual } from '../../lib/napkin/visuals';
import { DESIGN_MAX_CHARS, DESIGN_TIMER_MS, DESIGN_TIMER_WARN_MS, timerText } from '../../lib/napkin/play';
import { insertTranscript } from '../../lib/napkin/dictation';
import { cn } from '../../lib/utils';
import { CapacitySketch } from './CapacitySketch';
import { DictateButton } from './DictateButton';

// The written half of a scenario's design step (docs/napkin/spec.md, "Answering"): the capacity sketch
// above the prompt, then the text area with its counter, Dictate (DictateButton) and the optional 3:00 timer,
// Done and Show answer. The text lives in the step (NapkinStep), so it survives re-renders such as the numbers
// sheet opening.

const EMPTY_MESSAGE = 'Write something first, or use Show answer';

/** DesignSketch: "Your capacity sketch", drawn above a design step's prompt. */
export function DesignSketch({ sketch }: { sketch: CapacitySketchVisual }) {
  return (
    <section aria-label="Your capacity sketch" className="flex flex-col gap-2">
      <Label as="p" className="m-0">
        Your capacity sketch
      </Label>
      <CapacitySketch visual={sketch} />
    </section>
  );
}

// The optional pacing timer: a button until started, then the time left in place. It never submits.
function PacingTimer() {
  const [end, setEnd] = useState<number | null>(null);
  const [now, setNow] = useState(0);
  useEffect(() => {
    if (end === null) return;
    const handle = window.setInterval(() => {
      const at = Date.now();
      setNow(at);
      if (at >= end) window.clearInterval(handle);
    }, 250);
    return () => {
      window.clearInterval(handle);
    };
  }, [end]);
  if (end === null) {
    return (
      <Button
        onClick={() => {
          const at = Date.now();
          setNow(at);
          setEnd(at + DESIGN_TIMER_MS);
        }}
      >
        Start 3:00 timer
      </Button>
    );
  }
  const left = end - now;
  return (
    <span
      role="timer"
      aria-label="Time left"
      className={cn(
        'inline-flex h-11 items-center border px-4 font-mono text-[11px] tracking-[0.08em] uppercase tabular-nums',
        left < DESIGN_TIMER_WARN_MS ? 'border-accent text-accent' : 'border-ink-30',
      )}
    >
      {timerText(left)}
    </span>
  );
}

/**
 * WrittenAnswer: the design answer's text area (8 rows, up to 3,000 characters) and its tools. Once
 * answered it stays, read-only, with what was sent. Ctrl+Enter (⌘+Enter) is Done.
 */
export function WrittenAnswer({
  text,
  answered,
  busy,
  takeFocus,
  onText,
  onDone,
  onSkip,
}: {
  text: string;
  answered: boolean;
  busy: boolean;
  /** Focus the text area, as when Next lands on this step. */
  takeFocus: boolean;
  onText: (value: string) => void;
  onDone: () => void;
  onSkip: () => void;
}) {
  const id = useId();
  const area = useRef<HTMLTextAreaElement>(null);
  const [empty, setEmpty] = useState(false);
  const [dictation, setDictation] = useState('');
  // A take is being recorded or transcribed: Done and Show answer wait for it.
  const [dictating, setDictating] = useState(false);
  // Where the cursor goes once a dictated transcript is in the text.
  const caret = useRef<number | null>(null);
  useEffect(() => {
    if (takeFocus) area.current?.focus({ preventScroll: true });
  }, [takeFocus]);
  useLayoutEffect(() => {
    const el = area.current,
      at = caret.current;
    if (!el || at === null) return;
    caret.current = null;
    el.focus();
    el.setSelectionRange(at, at);
  }, [text]);

  // The transcript lands at the cursor (or over the selection). It is read from the text area itself:
  // you may have typed while it was transcribing. False when the answer was already sent.
  const insert = (transcript: string) => {
    const el = area.current;
    if (!el || el.readOnly) return false;
    const next = insertTranscript(el.value, el.selectionStart, el.selectionEnd, transcript, DESIGN_MAX_CHARS);
    caret.current = next.caret;
    onText(next.text);
    setEmpty(false);
    setDictation(next.truncated ? `Dictation cut to fit ${String(DESIGN_MAX_CHARS)} characters` : '');
    return true;
  };

  const done = () => {
    if (busy || answered || dictating) return;
    if (!text.trim()) {
      setEmpty(true);
      area.current?.focus();
      return;
    }
    onDone();
  };

  return (
    <div className="flex flex-col gap-2">
      <textarea
        ref={area}
        rows={8}
        maxLength={DESIGN_MAX_CHARS}
        aria-label="Your answer"
        aria-describedby={`${id}-count`}
        aria-invalid={empty ? true : undefined}
        placeholder="Talk it through like the interview: which way you scale, the numbers that say so, what you'd watch."
        value={text}
        readOnly={answered}
        onChange={event => {
          onText(event.target.value);
          setEmpty(false);
        }}
        onKeyDown={event => {
          if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) {
            event.preventDefault();
            done();
          }
        }}
        className={cn(
          'block min-h-[180px] w-full resize-y rounded-none border border-ink-30 bg-transparent px-3.5 py-3 text-[15.5px] leading-[1.55] placeholder:text-ink-60',
          'focus:border-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink',
          answered ? 'text-ink-60' : 'text-ink',
        )}
      />
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        {empty ? (
          <p id={`${id}-count`} role="alert" className="m-0 font-mono text-[12px] text-accent">
            {EMPTY_MESSAGE}
          </p>
        ) : (
          <Label as="p" className="m-0 tabular-nums" id={`${id}-count`}>
            {text.length} / {DESIGN_MAX_CHARS}
          </Label>
        )}
        <div className="flex flex-wrap gap-2">
          <DictateButton
            disabled={answered || busy}
            onTranscript={insert}
            onError={setDictation}
            onActive={setDictating}
          />
          {!answered && <PacingTimer />}
        </div>
      </div>
      {dictation && (
        <p role="alert" className="m-0 font-mono text-[12.5px] text-accent">
          {dictation}
        </p>
      )}
      {!answered && (
        <div className="flex flex-wrap gap-2.5">
          <Button variant="primary" disabled={busy || dictating} onClick={done}>
            Done
          </Button>
          <Button disabled={busy || dictating} onClick={onSkip}>
            Show answer
          </Button>
        </div>
      )}
    </div>
  );
}
