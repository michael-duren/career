import { Label } from '../ui';
import { WireIcon } from '../ui/icons';
import { cn } from '../../lib/utils';
import { pipeTerms, type PipeVisual } from '../../lib/napkin/visuals';
import type { ReactNode } from 'react';

function Term({ children, result = false }: { children: ReactNode; result?: boolean }) {
  return (
    <span
      className={cn(
        'flex items-center gap-2 border px-3 py-2 font-mono font-medium',
        result ? 'border-accent' : 'border-ink-30',
      )}
    >
      {children}
    </span>
  );
}

const Op = ({ children }: { children: ReactNode }) => (
  <span className="font-mono text-[12px] text-ink-60">{children}</span>
);

// UnitChain: bits on the wire to bytes per response as boxed terms, `25 Gbps ÷ 8 = 3.1 GB/s ÷ 1 MB =
// 3.1k/s`; the result is framed in the accent.
export function UnitChain({ visual }: { visual: PipeVisual }) {
  const terms = pipeTerms(visual);
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <Label as="p" className="m-0">
        Bits on the wire vs bytes per response
      </Label>
      <p
        role="img"
        aria-label={`${terms.link} ÷ 8 = ${terms.bytes}, ÷ ${terms.size} = ${terms.rate}`}
        className="m-0 flex flex-wrap items-center gap-2"
      >
        <Term>
          <WireIcon size={20} />
          {terms.link}
        </Term>
        <Op>÷ 8 =</Op>
        <Term>{terms.bytes}</Term>
        <Op>÷ {terms.size} =</Op>
        <Term result>{terms.rate}</Term>
      </p>
    </div>
  );
}
