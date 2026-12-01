import { useState } from 'react';
import { Box, Button, Switch } from '../ui';
import { loadSettings, saveGrading, type NapkinSettings as Settings } from '../../lib/napkin/api';
import { formatTime } from '../../lib/format';

// NapkinSettings: the rail's settings panel (docs/napkin/spec.md, "Claude grading"), collapsed. Opening it
// loads the AI grading switch, the model (NAPKIN_GRADER_MODEL), today's count against
// NAPKIN_GRADING_DAILY_LIMIT, and a pause after an error that would hit every request. Without a key the
// switch is locked and design answers are self-checked.

type Grading = Settings['grading'];

const message = (error: unknown, fallback: string) => (error instanceof Error ? error.message : fallback);

/** GradingPanel: the AI grading section of the settings panel, once loaded. */
export function GradingPanel({
  grading,
  saving,
  onToggle,
}: {
  grading: Grading;
  saving: boolean;
  onToggle: (on: boolean) => void;
}) {
  const on = grading.enabled && grading.keyConfigured;
  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center justify-between gap-3">
        <span id="napkin-grading-label" className="text-sm font-medium">
          AI grading of design answers
        </span>
        <Switch
          checked={on}
          locked={!grading.keyConfigured || saving}
          aria-labelledby="napkin-grading-label"
          onCheckedChange={onToggle}
        />
      </div>
      {!grading.keyConfigured && (
        <p className="m-0 text-[13.5px] text-ink-60">
          Needs ANTHROPIC_API_KEY on the server. Until then, design answers are self-checked.
        </p>
      )}
      <dl className="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-[13px]">
        <dt className="text-ink-60">Model</dt>
        <dd className="m-0 font-mono text-[12px] break-all">{grading.model}</dd>
        <dt className="text-ink-60">Today</dt>
        <dd className="m-0 font-mono text-[12px] tabular-nums">
          {grading.usedToday} / {grading.dailyLimit} requests
        </dd>
      </dl>
      {grading.pausedUntil && (
        <p className="m-0 text-[13.5px] text-accent">
          Paused until {formatTime(grading.pausedUntil)}
          {grading.pauseReason ? ` · ${grading.pauseReason}` : ''}
        </p>
      )}
      {on && grading.fallback === 'limit' && (
        <p className="m-0 text-[13.5px] text-ink-60">
          Today&apos;s limit is used up: new design answers are self-checked until tomorrow.
        </p>
      )}
      <p className="m-0 text-[12.5px] text-ink-60">
        Claude grades each design answer against its key points; those grades count toward XP. Each costs a few cents.
      </p>
    </div>
  );
}

/** NapkinSettings: the collapsed settings panel with AI grading. */
export function NapkinSettings() {
  const [grading, setGrading] = useState<Grading | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  // The loading line is drawn only while the panel is open, so a closed panel says nothing is loading.
  const [open, setOpen] = useState(false);

  const load = async () => {
    try {
      setGrading((await loadSettings()).grading);
      setError(null);
    } catch (err) {
      setError(message(err, 'Could not load the settings.'));
    }
  };

  const toggle = async (on: boolean) => {
    setSaving(true);
    setError(null);
    try {
      setGrading((await saveGrading(on)).grading);
    } catch (err) {
      setError(message(err, 'Could not save the setting.'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Box as="section" aria-label="Napkin settings" className="min-w-0 p-4 md:p-5">
      <details
        onToggle={event => {
          const opened = event.currentTarget.open;
          setOpen(opened);
          if (opened) void load();
        }}
      >
        <summary className="flex min-h-11 cursor-pointer list-none items-center justify-between gap-2 [&::-webkit-details-marker]:hidden">
          <span className="ui-section-header__title">Settings</span>
          <span className="ui-note">AI grading</span>
        </summary>
        <div className="mt-2 flex flex-col gap-3">
          {error && (
            <div className="flex flex-col items-start gap-2">
              <p role="alert" className="m-0 text-sm text-accent">
                {error}
              </p>
              <Button
                size="sm"
                onClick={() => {
                  void load();
                }}
              >
                Try again
              </Button>
            </div>
          )}
          {open && !grading && !error && <p className="m-0 text-sm text-ink-60">Loading the settings…</p>}
          {grading && (
            <GradingPanel
              grading={grading}
              saving={saving}
              onToggle={on => {
                void toggle(on);
              }}
            />
          )}
        </div>
      </details>
    </Box>
  );
}
