import type { RevealVisual } from '../../lib/napkin/visuals';
import { CharBoxes } from './CharBoxes';
import { ConstraintBars } from './ConstraintBars';
import { FanLanes } from './FanLanes';
import { LoadMeter } from './LoadMeter';
import { LogScale } from './LogScale';
import { NodeGrid } from './NodeGrid';
import { TimeStack } from './TimeStack';
import { UnitChain } from './UnitChain';

// RevealVisualView: the component for one visual object, picked by its type.
export function RevealVisualView({ visual }: { visual: RevealVisual }) {
  switch (visual.type) {
    case 'scale':
      return <LogScale visual={visual} />;
    case 'stack':
      return <TimeStack visual={visual} />;
    case 'fan':
      return <FanLanes visual={visual} />;
    case 'meter':
      return <LoadMeter visual={visual} />;
    case 'nodes':
      return <NodeGrid visual={visual} />;
    case 'duel':
      return <ConstraintBars visual={visual} />;
    case 'chars':
      return <CharBoxes visual={visual} />;
    case 'pipe':
      return <UnitChain visual={visual} />;
  }
}

// RevealVisuals: a reveal's visuals, stacked in the order the API sent them.
export function RevealVisuals({ visuals }: { visuals: RevealVisual[] }) {
  if (!visuals.length) return null;
  return (
    <div className="grid min-w-0 gap-3.5">
      {visuals.map((visual, i) => (
        <RevealVisualView key={`${visual.type}-${String(i)}`} visual={visual} />
      ))}
    </div>
  );
}
