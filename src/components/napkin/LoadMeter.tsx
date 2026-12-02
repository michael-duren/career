import { HatchFill, Label } from '../ui';
import { cn } from '../../lib/utils';
import { formatUnit } from '../../lib/napkin/format';
import { meterLayout, type MeterVisual } from '../../lib/napkin/visuals';

// A mark's label hangs off the side that keeps it inside the track.
const side = (pos: number) => (pos < 50 ? 'left-1' : 'right-1');

// LoadMeter: a hatched fill to the load against one box, with a dashed accent "scale ~X" mark and a
// solid "max ~Y" mark. The fill turns accent past the scale mark, and the caption says how far in
// words ("2.5× past one box", "near the limit", "35% of one box", "barely registers").
export function LoadMeter({ visual }: { visual: MeterVisual }) {
  const layout = meterLayout(visual);
  const hot = layout.state !== 'ok';
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <Label as="p" className="m-0">
        {visual.label}
      </Label>
      <div
        role="img"
        aria-label={`Meter filled to ${formatUnit(visual.value, visual.unit)}, scale out near ${formatUnit(visual.warn, visual.unit)}, one box tops out near ${formatUnit(visual.max, visual.unit)}`}
        className="relative mt-5 mb-5 h-[22px] border border-ink-30"
      >
        <HatchFill
          className={cn('absolute inset-y-0 left-0', hot && '[--ink:var(--accent)]')}
          style={{ width: `${String(layout.fill)}%` }}
        />
        <span
          className="absolute -top-1.5 -bottom-1.5 border-l border-dashed border-accent"
          style={{ left: `${String(layout.warnPos)}%` }}
        >
          <span
            className={cn(
              'absolute bottom-full pb-px font-mono text-[10px] whitespace-nowrap text-accent',
              side(layout.warnPos),
            )}
          >
            scale ~{formatUnit(visual.warn, visual.unit)}
          </span>
        </span>
        <span
          className="absolute -top-1.5 -bottom-1.5 border-l border-ink"
          style={{ left: `${String(layout.maxPos)}%` }}
        >
          <span
            className={cn(
              'absolute top-full pt-px font-mono text-[10px] whitespace-nowrap text-ink-60',
              side(layout.maxPos),
            )}
          >
            max ~{formatUnit(visual.max, visual.unit)}
          </span>
        </span>
      </div>
      <p className="m-0 font-mono text-[12.5px] text-ink-60">
        <b className="font-medium text-ink">{formatUnit(visual.value, visual.unit)}</b> ·{' '}
        <span className={cn(hot && 'text-accent')}>{layout.caption}</span>
      </p>
    </div>
  );
}
