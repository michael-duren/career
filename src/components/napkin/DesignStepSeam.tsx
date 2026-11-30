import { useEffect, useRef } from 'react';
import { Label, buttonClassName } from '../ui';
import type { CapacitySketch as CapacitySketchVisual } from '../../lib/napkin/visuals';
import { CapacitySketch } from './CapacitySketch';

// A scenario's last step is the design question. Its written answer, self-check and model answer are
// issue #226 (WrittenAnswer and KeyPointFeedback replace DesignStepSeam); until then the step shows the
// capacity sketch above the prompt, as it will, and offers only Show answer so the round reaches its summary.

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

/** DesignStepSeam: where the written answer goes; for now a note and Show answer (focused with takeFocus). */
export function DesignStepSeam({ busy, takeFocus, onSkip }: { busy: boolean; takeFocus: boolean; onSkip: () => void }) {
  const show = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (takeFocus) show.current?.focus({ preventScroll: true });
  }, [takeFocus]);
  return (
    <div className="flex flex-col gap-3">
      <p className="m-0 text-[13.5px] text-ink-60">
        Written design answers are not open yet. Show answer moves on to the round summary.
      </p>
      <div className="flex flex-wrap gap-2.5">
        <button ref={show} type="button" className={buttonClassName()} disabled={busy} onClick={onSkip}>
          Show answer
        </button>
      </div>
    </div>
  );
}
