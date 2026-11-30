import { HatchFill } from '../ui';
import { formatUnit } from '../../lib/napkin/format';
import { scaleLayout, type ScaleVisual } from '../../lib/napkin/visuals';

const at = (pos: number) => ({ left: `${String(pos)}%` });

// LogScale: your answer on a ÷10 … ×10 log axis around the true value. The hatched band is full
// credit, dashed lines mark zero credit when it starts inside 10×, and an accent pin is your answer
// (clamped with an arrow past 10×). Drawn in HTML so its labels stay readable at phone width.
export function LogScale({ visual }: { visual: ScaleVisual }) {
  const layout = scaleLayout(visual);
  const answer = formatUnit(visual.value, visual.unit);
  const truth = formatUnit(visual.truth, visual.unit);
  const arrow = layout.clipped === 'high' ? '▶ ' : layout.clipped === 'low' ? '◀ ' : '';
  return (
    <div
      role="img"
      aria-label={`Your answer ${answer} on a log scale against the answer, about ${truth}${layout.clipped ? ', more than 10× off' : ''}`}
      className="relative h-[82px] min-w-0 font-mono"
    >
      <span
        className="absolute top-0 -translate-x-1/2 whitespace-nowrap text-[11px] text-accent"
        style={at(layout.labelPos)}
      >
        you: {arrow}
        {answer}
      </span>
      <HatchFill
        className="absolute top-[26px] h-5 border border-ink-30 [--ink:var(--ink-30)]"
        style={{ left: `${String(layout.band.from)}%`, width: `${String(layout.band.to - layout.band.from)}%` }}
      />
      <span className="absolute top-[36px] right-[5%] left-[5%] border-t border-ink-60" />
      {layout.zeroLines.map(pos => (
        <span key={pos} className="absolute top-[24px] h-6 border-l border-dashed border-ink-30" style={at(pos)} />
      ))}
      {layout.ticks.map(tick => (
        <span key={tick.label}>
          <span className="absolute top-[32px] h-2 border-l border-ink-60" style={at(tick.pos)} />
          <span
            className="absolute top-[50px] -translate-x-1/2 text-[10px] leading-none text-ink-60"
            style={at(tick.pos)}
          >
            {tick.label}
          </span>
        </span>
      ))}
      <span className="absolute top-[22px] h-7 -translate-x-1/2 border-l-2 border-ink" style={at(50)} />
      <span className="absolute top-[66px] -translate-x-1/2 whitespace-nowrap text-[11px] text-ink" style={at(50)}>
        {truth}
      </span>
      <span
        className="absolute top-[19px] h-7 -translate-x-1/2 border-l-[2.5px] border-accent"
        style={at(layout.pin)}
      />
      <span className="absolute top-[16px] size-[7px] -translate-x-1/2 rounded-full bg-accent" style={at(layout.pin)} />
    </div>
  );
}
