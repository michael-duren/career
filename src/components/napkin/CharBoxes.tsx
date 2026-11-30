import { Label } from '../ui';
import { cn } from '../../lib/utils';
import { charsSample, type CharsVisual } from '../../lib/napkin/visuals';

// CharBoxes: a sample code of the right length in joined boxes; bits draw as small boxes.
export function CharBoxes({ visual }: { visual: CharsVisual }) {
  const bits = visual.base === 2;
  const sample = charsSample(visual);
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <Label as="p" className="m-0">
        {visual.length} {bits ? 'bits' : `base${String(visual.base)} characters`}, e.g.
      </Label>
      <div role="img" className="flex flex-wrap pl-px font-mono" aria-label={`for example ${sample.join('')}`}>
        {sample.map((char, i) => (
          <span
            key={i}
            aria-hidden="true"
            className={cn(
              '-ml-px grid place-items-center border border-ink',
              bits ? 'h-[30px] w-[22px] text-[13px]' : 'h-[46px] w-[38px] text-[22px]',
            )}
          >
            {char}
          </span>
        ))}
      </div>
    </div>
  );
}
