import { useEffect, useEffectEvent, useRef, useState } from 'react';
import MarkdownPreview from './MarkdownPreview';
import { Button, Label } from './ui';
import { weekRange } from '../lib/journal';
import type { JournalWeek, PersonalJournalEntry } from '../lib/workspace';
import { readJSON } from '../lib/http';

export type JournalKind = 'week' | 'personal';
export interface JournalItem<T> {
  entry: T;
  revision: string | null;
}
export type JournalEntry = JournalWeek | PersonalJournalEntry;

/** Same storage key the shared workspace editor used, so drafts saved before this page changed still recover. */
export function draftKey(kind: JournalKind) {
  let user = 'user';
  try {
    user = (localStorage.getItem('auth_username') ?? '') || 'user';
  } catch {
    /* Storage is optional. */
  }
  return `career-workspace:v1:${user}:${kind}`;
}
/** A draft left by an unsaved edit, if any. */
export function readDraft<T extends JournalEntry>(kind: JournalKind): JournalItem<T> | null {
  try {
    const raw = localStorage.getItem(draftKey(kind));
    if (!raw) return null;
    const draft: unknown = JSON.parse(raw);
    if (typeof draft !== 'object' || draft === null || !('entry' in draft)) return null;
    const { entry } = draft;
    const revision = 'revision' in draft ? draft.revision : null;
    if (
      typeof entry === 'object' &&
      entry !== null &&
      'body' in entry &&
      typeof entry.body === 'string' &&
      'tags' in entry &&
      Array.isArray(entry.tags)
    )
      // The rest of the entry is what this page wrote; it is trusted as before.
      return { entry: entry as T, revision: typeof revision === 'string' ? revision : null };
  } catch {
    /* Unreadable drafts are ignored. */
  }
  return null;
}
export function clearDraft(kind: JournalKind) {
  try {
    localStorage.removeItem(draftKey(kind));
  } catch {
    /* Storage is optional. */
  }
}

/** The API's error message, when the body has a non-empty one. */
function errorText(body: unknown): string | undefined {
  if (typeof body !== 'object' || body === null || !('error' in body)) return undefined;
  return typeof body.error === 'string' && body.error !== '' ? body.error : undefined;
}

export function signInAgain(): never {
  location.assign(`/login?redirect=${encodeURIComponent(location.pathname + location.search)}`);
  throw new Error('Your session expired. Sign in again.');
}
/** An API error that keeps its HTTP status (409 means the entry changed since it was read). */
export class RequestError extends Error {
  constructor(
    message: string,
    readonly status: number,
  ) {
    super(message);
  }
}
export async function journalRequest<T>(kind: JournalKind, method: 'POST' | 'DELETE', input: unknown): Promise<T> {
  const response = await fetch(`/api/entries/${kind}`, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  });
  if (response.status === 401) signInAgain();
  const result = await readJSON(response, 'Request failed. Please retry.');
  if (!response.ok) throw new RequestError(errorText(result) ?? 'Request failed. Please retry.', response.status);
  // The response is the server's own type, trusted as before.
  return result as T;
}
/** One saved entry with its current revision, or null when it no longer exists. */
export async function fetchEntry<T extends JournalEntry>(
  kind: JournalKind,
  id: string,
): Promise<JournalItem<T> | null> {
  const response = await fetch(`/api/entries/${kind}?id=${encodeURIComponent(id)}`, { cache: 'no-store' });
  if (response.status === 401) signInAgain();
  if (response.status === 404) return null;
  const result = await readJSON(response, 'This entry could not load.');
  if (!response.ok) throw new RequestError(errorText(result) ?? 'This entry could not load.', response.status);
  // Only the { entry, revision } envelope is checked; the entry is the server's own type.
  if (typeof result !== 'object' || result === null || !('entry' in result) || !('revision' in result)) {
    throw new RequestError('This entry could not load.', response.status);
  }
  const { entry, revision } = result;
  if (typeof entry !== 'object' || entry === null || (revision !== null && typeof revision !== 'string')) {
    throw new RequestError('This entry could not load.', response.status);
  }
  return { entry: entry as T, revision };
}

export const entryId = (entry: JournalEntry) => ('slug' in entry ? entry.slug : entry.id);

/** Writing for a journal entry: title, date and summary (personal), tags, then Markdown with a preview. */
export function JournalEditor({
  kind,
  item,
  isNew,
  recovered,
  onSaved,
  onCancel,
  onDeleted,
  onDirtyChange,
}: {
  kind: JournalKind;
  item: JournalItem<JournalEntry>;
  isNew: boolean;
  recovered?: boolean | undefined;
  onSaved: (saved: JournalItem<JournalEntry>) => void;
  onCancel: () => void;
  onDeleted: (id: string) => void;
  onDirtyChange?: (dirty: boolean) => void;
}) {
  const [entry, setEntry] = useState(item.entry);
  const [tags, setTags] = useState(item.entry.tags.join(', '));
  const [dirty, setDirty] = useState(!!recovered);
  const [preview, setPreview] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [status, setStatus] = useState(recovered ? 'Recovered your unsaved draft.' : '');
  const [revision, setRevision] = useState(item.revision);
  const [conflict, setConflict] = useState(false);
  const first = useRef<HTMLInputElement & HTMLTextAreaElement>(null);

  useEffect(() => {
    first.current?.focus();
  }, []);
  // An effect event, so a new callback from the parent does not count as a change.
  const reportDirty = useEffectEvent((value: boolean) => {
    onDirtyChange?.(value);
  });
  useEffect(() => {
    reportDirty(dirty);
  }, [dirty]);
  useEffect(
    () => () => {
      reportDirty(false);
    },
    [],
  );
  useEffect(() => {
    if (!dirty) return;
    const onLeave = (event: BeforeUnloadEvent) => {
      event.preventDefault();
    };
    window.addEventListener('beforeunload', onLeave);
    return () => {
      window.removeEventListener('beforeunload', onLeave);
    };
  }, [dirty]);

  /**
   * Keeps the unsaved edit in local storage. Called from every handler that changes the entry, its tags
   * or (while dirty) its revision; a recovered draft is already stored as it is.
   */
  function saveDraft(next: JournalEntry, nextTags: string, nextRevision: string | null) {
    try {
      localStorage.setItem(draftKey(kind), JSON.stringify({ entry: withTags(next, nextTags), revision: nextRevision }));
    } catch {
      setStatus('Local draft could not be saved. Keep this tab open until you save.');
    }
  }
  function change(patch: Partial<PersonalJournalEntry> & Partial<JournalWeek>) {
    const next = { ...entry, ...patch };
    setEntry(next);
    setDirty(true);
    setStatus('Unsaved changes');
    saveDraft(next, tags, revision);
  }
  async function save() {
    setBusy(true);
    setError('');
    try {
      const saved = await journalRequest<{ entry: JournalEntry; revision: string }>(kind, 'POST', {
        entry: withTags(entry, tags),
        revision,
      });
      clearDraft(kind);
      setDirty(false);
      window.dispatchEvent(new Event('workspace-saved'));
      onSaved(saved);
    } catch (e) {
      fail(e, true);
    }
  }
  /** Only a save of an existing entry can recover from a conflict by saving over the newer revision. */
  function fail(e: unknown, saving = false) {
    setError((e as Error).message);
    setConflict(saving && !isNew && e instanceof RequestError && e.status === 409);
    setBusy(false);
  }
  /** After a conflict: adopt the latest saved revision but keep what was typed, so Save replaces it. */
  async function takeLatest() {
    setBusy(true);
    try {
      const latest = isNew ? null : await fetchEntry(kind, entryId(entry));
      const nextRevision = latest?.revision ?? null;
      setRevision(nextRevision);
      setConflict(false);
      setError('');
      setStatus(
        latest
          ? 'Loaded the latest saved revision. Save replaces it with your text.'
          : 'The saved entry is gone. Save creates it again with your text.',
      );
      if (dirty) saveDraft(entry, tags, nextRevision);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  async function remove() {
    if (!window.confirm(`Delete ${titleOf(entry)}? This cannot be undone.`)) return;
    setBusy(true);
    setError('');
    try {
      await journalRequest(kind, 'DELETE', { id: entryId(entry), revision });
      clearDraft(kind);
      setDirty(false);
      window.dispatchEvent(new Event('workspace-saved'));
      onDeleted(entryId(entry));
    } catch (e) {
      fail(e);
    }
  }
  function cancel() {
    clearDraft(kind);
    setDirty(false);
    onCancel();
  }

  const heading = 'slug' in entry ? `Week ${String(entry.week)}` : isNew ? 'New entry' : 'Edit entry';
  const meta = 'slug' in entry ? `${weekRange(entry.dates)}, ${String(entry.year)}` : 'Personal journal';
  return (
    <form
      className="flex min-w-0 flex-col gap-5"
      aria-label={`Edit ${'slug' in entry ? `week ${String(entry.week)}` : 'personal entry'}`}
      onSubmit={event => {
        event.preventDefault();
        void save();
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label>{meta}</Label>
        <h2 className="m-0 text-[28px] font-light leading-tight md:text-[32px]">{heading}</h2>
      </div>
      <fieldset disabled={busy} className="m-0 flex min-w-0 flex-col gap-5 border-0 p-0 disabled:opacity-60">
        {'id' in entry && (
          <>
            <label className="ui-field">
              <span className="ui-label">Title</span>
              <input
                ref={first}
                className="ui-field__input"
                required
                maxLength={200}
                value={entry.title}
                onChange={event => {
                  change({ title: event.target.value });
                }}
              />
            </label>
            <div className="grid gap-5 sm:grid-cols-[180px_minmax(0,1fr)]">
              <label className="ui-field">
                <span className="ui-label">Date (blank for background)</span>
                <input
                  className="ui-field__input"
                  type="date"
                  value={entry.date}
                  onChange={event => {
                    change({ date: event.target.value });
                  }}
                />
              </label>
              <label className="ui-field">
                <span className="ui-label">Summary</span>
                <input
                  className="ui-field__input"
                  maxLength={1000}
                  value={entry.description}
                  onChange={event => {
                    change({ description: event.target.value });
                  }}
                />
              </label>
            </div>
          </>
        )}
        <label className="ui-field">
          <span className="ui-label">Tags, comma separated</span>
          <input
            className="ui-field__input"
            maxLength={2000}
            value={tags}
            onChange={event => {
              setTags(event.target.value);
              setDirty(true);
              setStatus('Unsaved changes');
              saveDraft(entry, event.target.value, revision);
            }}
          />
        </label>
        <div className="flex flex-col gap-2">
          <div className="flex items-center justify-between gap-3">
            <span className="ui-label" id={`${kind}-body-label`}>
              Markdown
            </span>
            <div className="flex gap-2">
              <Button
                size="sm"
                aria-pressed={!preview}
                onClick={() => {
                  setPreview(false);
                }}
              >
                Write
              </Button>
              <Button
                size="sm"
                aria-pressed={preview}
                onClick={() => {
                  setPreview(true);
                }}
              >
                Preview
              </Button>
            </div>
          </div>
          {preview ? (
            <div className="min-h-72 border border-ink-30 p-4">
              <MarkdownPreview body={entry.body} />
            </div>
          ) : (
            <textarea
              ref={'slug' in entry ? first : undefined}
              aria-labelledby={`${kind}-body-label`}
              className="min-h-80 w-full resize-y border border-ink-30 bg-transparent p-3 font-mono text-sm leading-relaxed text-ink placeholder:text-ink-60 focus:border-ink"
              maxLength={100000}
              value={entry.body}
              placeholder="Write your thoughts. Markdown, lists, links, and code blocks are welcome."
              onChange={event => {
                change({ body: event.target.value });
              }}
            />
          )}
        </div>
        <div className="flex flex-wrap gap-2">
          <Button type="submit" variant="primary">
            {busy ? 'Saving…' : 'Save'}
          </Button>
          <Button onClick={cancel}>Cancel</Button>
          {!isNew && (
            <Button variant="danger" className="ml-auto" onClick={() => void remove()}>
              Delete
            </Button>
          )}
        </div>
      </fieldset>
      {error && (
        <div role="alert" className="flex flex-col gap-3 border border-accent p-3 text-sm text-ink">
          <p className="m-0">
            {error}
            {conflict && ' Someone saved this entry after you opened it. Your text is still here.'}
          </p>
          {conflict && (
            <Button size="sm" className="self-start" disabled={busy} onClick={() => void takeLatest()}>
              Keep my text and save over it
            </Button>
          )}
        </div>
      )}
      <p role="status" className="m-0 font-mono text-xs text-ink-60">
        {status}
      </p>
    </form>
  );
}

function withTags(entry: JournalEntry, tags: string): JournalEntry {
  return {
    ...entry,
    tags: [
      ...new Set(
        tags
          .split(',')
          .map(tag => tag.trim())
          .filter(Boolean),
      ),
    ].slice(0, 30),
  };
}
function titleOf(entry: JournalEntry) {
  return 'slug' in entry ? `Week ${String(entry.week)}` : entry.title || 'this entry';
}
