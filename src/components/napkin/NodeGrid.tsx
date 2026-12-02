import { Label } from '../ui';
import { nodesLayout, type NodesVisual } from '../../lib/napkin/visuals';
import { NapkinIcon } from './NapkinIcon';

// NodeGrid: one small boxed icon per node, up to 40, then "+N".
export function NodeGrid({ visual }: { visual: NodesVisual }) {
  const { shown, more } = nodesLayout(visual);
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <Label as="p" className="m-0">
        {visual.count} × {visual.label}
      </Label>
      <div
        role="img"
        aria-label={`${String(visual.count)} ${visual.count === 1 ? 'box' : 'boxes'}, one per node`}
        className="flex flex-wrap items-center gap-1"
      >
        {Array.from({ length: shown }, (_, i) => (
          <span key={i} className="grid size-[30px] place-items-center border border-ink-30">
            <NapkinIcon name={visual.icon} size={20} />
          </span>
        ))}
        {more > 0 && <span className="pl-1.5 font-mono text-[13px] text-accent">+{more}</span>}
      </div>
    </div>
  );
}
