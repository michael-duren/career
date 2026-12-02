import { Label } from '../ui';
import { cn } from '../../lib/utils';
import { duelLayout, type DuelVisual } from '../../lib/napkin/visuals';
import { NapkinIcon } from './NapkinIcon';

// ConstraintBars: nodes needed by each constraint (memory vs ops/s). The one that needs the most sets
// the count: the longest bar, drawn in the accent, on a row in full ink.
export function ConstraintBars({ visual }: { visual: DuelVisual }) {
  const rows = duelLayout(visual);
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <Label as="p" className="m-0">
        Nodes needed by each constraint
      </Label>
      <ul className="m-0 grid list-none gap-1.5 p-0">
        {rows.map(row => (
          <li
            key={row.label}
            className={cn(
              'grid grid-cols-[16px_64px_minmax(0,1fr)_32px] items-center gap-2.5 text-[13.5px]',
              row.win ? 'text-ink' : 'text-ink-60',
            )}
          >
            <NapkinIcon name={row.icon} />
            <span>{row.label}</span>
            <span
              role="img"
              aria-label={`${row.label} bar, ${String(row.nodes)} ${row.nodes === 1 ? 'node' : 'nodes'}${row.win ? ', the longest' : ''}`}
              className="relative h-3 border border-ink-30"
            >
              <span
                className={cn('absolute inset-y-0 left-0', row.win ? 'bg-accent' : 'bg-ink-30')}
                style={{ width: `${String(row.width)}%` }}
              />
            </span>
            <b className="text-right font-mono font-medium">
              {row.nodes}
              {row.win && <span className="ui-sr-only"> nodes, sets the count</span>}
            </b>
          </li>
        ))}
      </ul>
    </div>
  );
}
