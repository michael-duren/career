import { Label } from '../ui';
import { cn } from '../../lib/utils';
import { formatMs } from '../../lib/napkin/format';
import { fanLayout, type FanVisual } from '../../lib/napkin/visuals';

function Mode({ name, total, asked }: { name: string; total: string; asked: boolean }) {
  return (
    <div className="flex flex-col gap-0.5 font-mono text-[10.5px] tracking-[0.08em] uppercase">
      <span className={asked ? 'text-accent' : 'text-ink-60'}>
        {name}
        {asked && <span className="ui-sr-only"> (asked)</span>}
      </span>
      <span className="tracking-normal text-ink-60 normal-case">{total}</span>
    </div>
  );
}

// FanLanes: the same shards called in parallel (lanes that finish at the slowest call) and one after
// another (a chain of calls), on one time scale. The mode the question asked about is drawn solid
// with an accent label; the other is faint.
export function FanLanes({ visual }: { visual: FanVisual }) {
  const layout = fanLayout(visual);
  const solid = (asked: boolean) => (asked ? 'bg-ink' : 'bg-ink-30');
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <Label as="p" className="m-0">
        Same {layout.calls} {layout.calls === 1 ? 'shard' : 'shards'}, both ways, one time scale
      </Label>
      <div className="grid grid-cols-[84px_minmax(0,1fr)] items-start gap-x-2 gap-y-4">
        <Mode name="Parallel" total={`≈ ${formatMs(layout.parallelMs)}`} asked={visual.parallel} />
        <div
          role="img"
          aria-label={`${String(layout.calls)} parallel ${layout.calls === 1 ? 'call' : 'calls'}, done when the slowest finishes, about ${formatMs(layout.parallelMs)}`}
          className="flex flex-col gap-[3px] pt-0.5"
        >
          {layout.lanes.map((width, j) => (
            <span
              key={j}
              className={cn('block h-[7px] min-w-0.5', solid(visual.parallel))}
              style={{ width: `${String(width)}%` }}
            />
          ))}
          {layout.hiddenLanes > 0 && (
            <span className="font-mono text-[10.5px] text-ink-60">… {layout.hiddenLanes} more lanes</span>
          )}
        </div>
        <Mode name="Sequential" total={`= ${formatMs(layout.sequentialMs)}`} asked={!visual.parallel} />
        <div
          role="img"
          aria-label={`${String(layout.calls)} ${layout.calls === 1 ? 'call' : 'calls'} one after another, ${formatMs(layout.sequentialMs)} in all`}
          className="flex pt-0.5"
        >
          {Array.from({ length: layout.calls }, (_, j) => (
            <span
              key={j}
              className={cn('block h-2.5 border-r border-paper', solid(!visual.parallel))}
              style={{ width: `${String(layout.callWidth)}%` }}
            />
          ))}
        </div>
      </div>
    </div>
  );
}
