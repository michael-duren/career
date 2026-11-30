import { ArrowRightIcon } from '../ui/icons';
import { cn } from '../../lib/utils';
import type { PathHop, RequestPath as RequestPathVisual } from '../../lib/napkin/visuals';
import { NapkinIcon } from './NapkinIcon';

const START: PathHop = { label: 'app server', icon: 'server' };

// RequestPath: the hops of a latency question, drawn before answering: a dashed "app server" start,
// then a box per hop with its icon, joined by arrows. No numbers.
export function RequestPath({ visual }: { visual: RequestPathVisual }) {
  return (
    <ol aria-label="Request path" className="m-0 flex list-none flex-wrap items-center gap-1.5 p-0">
      {[START, ...visual.hops].map((hop, i) => (
        <li key={`${hop.label}-${String(i)}`} className="flex min-w-0 items-center gap-1.5">
          {i > 0 && <ArrowRightIcon size={14} className="text-ink-60" />}
          <span
            className={cn(
              'flex max-w-[220px] items-center gap-2 border px-2.5 py-[7px] text-[13.5px] leading-tight',
              i === 0 ? 'border-dashed border-ink-30 text-ink-60' : 'border-ink-30',
            )}
          >
            <NapkinIcon name={hop.icon} size={18} />
            <span>{hop.label}</span>
          </span>
        </li>
      ))}
    </ol>
  );
}
