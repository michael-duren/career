import { Box, HatchFill } from '../ui';
import { ArrowRightIcon } from '../ui/icons';
import type { CapacitySketch as CapacitySketchVisual } from '../../lib/napkin/visuals';
import { NapkinIcon } from './NapkinIcon';

// CapacitySketch: the end of a scenario. Clients (dashed) → a hatched Box per component with its icon,
// count and a handwritten note on what sets the count.
export function CapacitySketch({ visual }: { visual: CapacitySketchVisual }) {
  return (
    <ol aria-label="Capacity sketch" className="m-0 flex list-none flex-wrap items-stretch gap-2 p-0">
      <li className="flex min-w-[90px] flex-[0_1_100px] flex-col gap-1 border border-dashed border-ink-30 px-3 py-2.5 text-ink-60">
        <NapkinIcon name="users" size={24} />
        <span className="font-mono text-[10.5px] tracking-[0.1em] uppercase">Clients</span>
      </li>
      {visual.components.map(component => (
        <li key={component.name} className="flex min-w-0 flex-[1_1_150px] items-stretch gap-2 sm:max-w-[240px]">
          <ArrowRightIcon size={14} className="self-center text-ink-60" />
          <Box className="flex min-w-0 flex-1 flex-col gap-0.5 px-3 py-2.5">
            <HatchFill className="absolute inset-0 [--ink:var(--ink-07)]" />
            <NapkinIcon name={component.icon} size={24} className="relative mb-1" />
            <span className="relative font-mono text-[10.5px] tracking-[0.1em] text-ink-60 uppercase">
              {component.name}
            </span>
            <span className="relative font-mono text-[16px]">{component.count}</span>
            <span className="ui-note relative leading-tight">{component.reason}</span>
          </Box>
        </li>
      ))}
    </ol>
  );
}
