import { HatchFill, Label } from '../ui';
import { cn } from '../../lib/utils';
import { formatMs } from '../../lib/napkin/format';
import { stackLayout, type StackVisual } from '../../lib/napkin/visuals';
import { NapkinIcon } from './NapkinIcon';

// Segments narrower than this (percent of the bar) leave their time to the legend.
const LABEL_MIN_WIDTH = 11;

// TimeStack: one bar split by hop in proportion to time, the largest hop in the accent, then a legend
// of hops with icon and time. With a target: a dashed target line and either the hatched time left for
// app work or, in the accent, the time over the target (the legend says "over" in words too).
export function TimeStack({ visual }: { visual: StackVisual }) {
  const layout = stackLayout(visual);
  const target = visual.target;
  const over = layout.over > 0;
  const big = layout.segments.find(seg => seg.big);
  const hops = `${String(layout.segments.length)} ${layout.segments.length === 1 ? 'hop' : 'hops'}`;
  const targetText =
    target === undefined
      ? ''
      : `, target ${formatMs(target)}, ${over ? `over by ${formatMs(layout.over)}` : `${formatMs(layout.left)} left`}`;
  const alt = `Bar of ${hops}, ${formatMs(layout.total)} in all${
    big ? `, the largest ${big.label} at ${formatMs(big.ms)}` : ''
  }${targetText}`;
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <Label as="p" className="m-0">
        Where the time goes · total {formatMs(layout.total)}
      </Label>
      <div role="img" aria-label={alt} className="relative mt-5 flex h-[30px] border border-ink-30">
        {layout.segments.map((seg, i) => (
          <span
            key={`${seg.label}-${String(i)}`}
            className={cn(
              'grid h-full place-items-center overflow-hidden border-r border-paper font-mono text-[11px] whitespace-nowrap',
              seg.big ? 'bg-accent text-paper' : i % 2 ? 'bg-ink-14 text-ink' : 'bg-ink-30 text-ink',
            )}
            style={{ width: `${String(seg.width)}%` }}
          >
            {seg.width > LABEL_MIN_WIDTH ? formatMs(seg.ms) : ''}
          </span>
        ))}
        {layout.left > 0 && (
          <span
            className="relative grid h-full place-items-center overflow-hidden font-mono text-[11px] whitespace-nowrap"
            style={{ width: `${String(layout.leftWidth)}%` }}
          >
            <HatchFill className="absolute inset-0 [--ink:var(--ink-30)]" />
            <span className="relative">{layout.leftWidth > 14 ? `${formatMs(layout.left)} left` : ''}</span>
          </span>
        )}
        {layout.targetPos !== null && target !== undefined && (
          <span
            className={cn(
              'absolute -top-[18px] -bottom-1 border-l-2 border-dashed',
              over ? 'border-accent' : 'border-ink',
            )}
            style={{ left: `${String(layout.targetPos)}%` }}
          >
            <span
              className={cn(
                'absolute top-0 font-mono text-[10.5px] font-medium whitespace-nowrap',
                layout.targetPos < 50 ? 'left-1' : 'right-1',
                over ? 'text-accent' : 'text-ink',
              )}
            >
              target {formatMs(target)}
            </span>
          </span>
        )}
      </div>
      <ul className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(220px,1fr))] gap-x-4 gap-y-1 p-0 text-[13px]">
        {layout.segments.map((seg, i) => (
          <li key={`${seg.label}-${String(i)}`} className="flex items-center gap-2">
            <NapkinIcon name={seg.icon} className="text-ink-60" />
            <span className="min-w-0 flex-1">{seg.label}</span>
            <b className={cn('font-mono text-[12.5px] font-medium', seg.big && 'text-accent')}>{formatMs(seg.ms)}</b>
          </li>
        ))}
        {target !== undefined && !over && (
          <li className="flex items-center gap-2">
            <HatchFill className="h-3 w-4 flex-none border border-ink-30 [--ink:var(--ink-30)]" />
            <span className="min-w-0 flex-1">left for app work</span>
            <b className="font-mono text-[12.5px] font-medium">{formatMs(layout.left)}</b>
          </li>
        )}
        {over && (
          <li className="flex items-center gap-2">
            <span aria-hidden="true" className="h-3 w-4 flex-none border border-accent bg-accent" />
            <span className="min-w-0 flex-1">over the target by</span>
            <b className="font-mono text-[12.5px] font-medium text-accent">{formatMs(layout.over)}</b>
          </li>
        )}
      </ul>
    </div>
  );
}
