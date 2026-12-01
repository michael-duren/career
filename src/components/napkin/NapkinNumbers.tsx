import { useEffect, useState } from 'react';
import { Box } from '../ui';
import { loadSheet, type NapkinSheet } from '../../lib/napkin/api';
import { NapkinHeader } from './NapkinHeader';
import { SheetGroup } from './SheetGroup';

// NapkinNumbers: /napkin/numbers, the numbers sheet as a full page for reading away from a round
// (docs/napkin/spec.md, "Pages"). Reading it here marks nothing open book: only the play page's rail
// does that, while a question is open.

/** NapkinNumbersView: the sheet's groups in boxes, or its loading or error line. */
export function NapkinNumbersView({ sheet, error }: { sheet: NapkinSheet | null; error: string | null }) {
  return (
    <>
      <NapkinHeader label={`Numbers to know · sheet ${sheet?.version ?? '…'}`} title="Numbers" current="numbers">
        <p className="ui-note m-0 max-w-[30ch] !text-[16px]">Read freely here: no open-book penalty.</p>
      </NapkinHeader>
      <div className="mt-6 md:mt-[30px]">
        {error && (
          <p role="alert" className="m-0 text-sm text-accent">
            {error}
          </p>
        )}
        {!sheet && !error && <p className="m-0 text-sm text-ink-60">Loading the sheet…</p>}
        {sheet && (
          <div className="grid items-start gap-5 md:grid-cols-2 xl:grid-cols-3">
            {sheet.groups.map(group => (
              <Box key={group.name} as="section" aria-label={group.name} className="min-w-0 p-4 md:p-5">
                <SheetGroup group={group} level={2} />
              </Box>
            ))}
          </div>
        )}
      </div>
    </>
  );
}

/** NapkinNumbers: loads the sheet and draws it. */
export function NapkinNumbers() {
  const [sheet, setSheet] = useState<NapkinSheet | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    loadSheet().then(
      value => {
        if (live) setSheet(value);
      },
      (err: unknown) => {
        if (live) setError(err instanceof Error ? err.message : 'Could not load the numbers sheet.');
      },
    );
    return () => {
      live = false;
    };
  }, []);
  return <NapkinNumbersView sheet={sheet} error={error} />;
}
