import type { NapkinSheet } from '../../lib/napkin/api';
import { NapkinIcon } from './NapkinIcon';

/** One group of the numbers sheet (docs/napkin/spec.md, "Numbers sheet"). */
export type NapkinSheetGroup = NapkinSheet['groups'][number];

// SheetGroup: one group of the numbers sheet, its icon and name over label and value rows, with the
// handwritten "scale at" note under a value. The play page's rail and /napkin/numbers both draw it.
export function SheetGroup({ group, level = 3 }: { group: NapkinSheetGroup; level?: 2 | 3 }) {
  const Heading = level === 2 ? 'h2' : 'h3';
  return (
    <div className="flex flex-col gap-1">
      <Heading className="m-0 flex items-center gap-1.5 font-mono text-[10.5px] font-medium tracking-[0.1em] text-ink-60 uppercase">
        <NapkinIcon name={group.icon} size={14} />
        {group.name}
      </Heading>
      <dl className="m-0 grid grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)] gap-x-2.5 gap-y-1 text-[13px]">
        {group.rows.map(row => (
          <div key={row.label} className="contents">
            <dt className="text-ink-60">{row.label}</dt>
            <dd className="m-0 font-mono text-[12px]">
              {row.value}
              {row.scale && <span className="ui-note block !text-[13px]">{row.scale}</span>}
            </dd>
          </div>
        ))}
      </dl>
    </div>
  );
}
