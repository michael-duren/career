import { useEffect, useEffectEvent, useRef, useState } from 'react';
import RunningRecorder, { RunningClips } from './RunningRecorder';
import { AudioThoughts } from './AudioThoughts';
import MarkdownPreview from './MarkdownPreview';
import type { JournalWeek, WorkspaceEntry as Entry, EntryKind, NoteTodo } from '../lib/workspace';
import { getEntryId as entryId, getEntryTitle as entryTitle } from '../lib/workspace';
import EntryFields, { EntryChecklist } from './EntryFields';
import { NoteTodos, TagInput } from './NoteInputs';
import { appendDailyEntry, localDate, newWeek } from '../lib/workspace';
import type { Note, RunningNote } from '../lib/workspace';
import { THOUGHT_PLACEHOLDER, isAutoTitle, matchesThought, thoughtDate, thoughtTitle } from '../lib/audio-thoughts';
import { filterNotes, noteCardDate, noteStats, topicCounts, withoutTitleHeading } from '../lib/note-card';
import { NotesList } from './NotesList';
import { Button, Label, buttonClassName } from './ui';
import type { BookType } from '../lib/books';
import { pauseSync, queuedClips, removeClip, syncClips, takesForThought, type QueuedClip } from '../lib/running-queue';
import { readJSON } from '../lib/http';

// The editor's controls use the Architect tokens and button primitive (docs/redesign/design-system.md).
const field =
  'w-full border border-solid border-ink-30 bg-paper px-3 py-2 text-ink placeholder:text-ink-60 focus:border-ink';
const button = buttonClassName();
const primary = buttonClassName({ variant: 'primary' });
const danger = buttonClassName({ variant: 'danger' });
/** A secondary button that fills with ink while pressed (Write / Preview). */
const toggle = `${button} aria-pressed:!bg-ink aria-pressed:!text-paper`;
const labels = {
  run: 'audio thought',
  personal: 'personal journal entry',
  note: 'note',
  week: 'week',
  book: 'book, course, or paper',
  company: 'company',
  document: 'page',
};

interface EntryResult {
  entry: Entry;
  revision: string;
}
function signInAgain(): never {
  location.assign(`/login?redirect=${encodeURIComponent(location.pathname + location.search)}`);
  throw new Error('Your session expired. Sign in again.');
}
const FAILED = 'Request failed. Please retry.';
/** The API's error message, when the body has a non-empty one. */
function errorText(body: unknown): string | undefined {
  if (typeof body !== 'object' || body === null || !('error' in body)) return undefined;
  return typeof body.error === 'string' && body.error !== '' ? body.error : undefined;
}
/**
 * The API's { entry, revision } envelope. Only the envelope is checked: the entry is the server's
 * own type, which the editor trusts as it did before.
 */
function entryResult(value: unknown): EntryResult {
  if (typeof value !== 'object' || value === null || !('entry' in value) || !('revision' in value)) {
    throw new Error(FAILED);
  }
  const { entry, revision } = value;
  if (typeof entry !== 'object' || entry === null || typeof revision !== 'string') throw new Error(FAILED);
  return { entry: entry as Entry, revision };
}
/** Every entry of a kind, a page of 100 at a time. */
async function listEntries(kind: EntryKind): Promise<EntryResult[]> {
  const entries: EntryResult[] = [];
  let offset = 0;
  do {
    const response = await fetch(`/api/entries/${kind}?limit=100&offset=${String(offset)}`, { cache: 'no-store' });
    if (response.status === 401) signInAgain();
    const page = await readJSON(response, FAILED);
    if (!response.ok) throw new Error(errorText(page) ?? FAILED);
    if (typeof page !== 'object' || page === null || !('entries' in page) || !Array.isArray(page.entries)) {
      throw new Error(FAILED);
    }
    entries.push(...page.entries.map(entryResult));
    const next = 'nextOffset' in page ? page.nextOffset : undefined;
    offset = typeof next === 'number' ? next : -1;
  } while (offset >= 0);
  return entries;
}
async function request(kind: EntryKind, method = 'GET', input?: unknown, id?: string): Promise<unknown> {
  const query = id ? `?id=${encodeURIComponent(id)}` : '';
  const response = await fetch(
    `/api/entries/${kind}${method === 'GET' ? query : ''}`,
    method === 'GET'
      ? { cache: 'no-store' }
      : {
          method,
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(input),
        },
  );
  if (response.status === 401) signInAgain();
  const result = await readJSON(response, FAILED);
  if (!response.ok) throw Object.assign(new Error(errorText(result) ?? FAILED), { status: response.status });
  return result;
}
const httpStatus = (e: unknown) => (e as { status?: number }).status;

function draftKey(kind: string) {
  const username = localStorage.getItem('auth_username');
  return `career-workspace:v1:${username === null || username === '' ? 'user' : username}:${kind}`;
}
/** The recordedAt of each clip in a running status response; clips without one are skipped. */
function clipTimes(result: unknown): string[] {
  if (typeof result !== 'object' || result === null || !('clips' in result) || !Array.isArray(result.clips)) return [];
  return result.clips.flatMap((clip: unknown) =>
    typeof clip === 'object' && clip !== null && 'recordedAt' in clip && typeof clip.recordedAt === 'string'
      ? [clip.recordedAt]
      : [],
  );
}
/** A draft saved in local storage: an entry with a string body and a tags array, and its base revision. */
function savedDraft(value: unknown): { entry: Entry; revision: string | null } | null {
  if (typeof value !== 'object' || value === null || !('entry' in value)) return null;
  const { entry } = value;
  if (typeof entry !== 'object' || entry === null || !('body' in entry) || !('tags' in entry)) return null;
  if (typeof entry.body !== 'string' || !Array.isArray(entry.tags)) return null;
  const revision = 'revision' in value && typeof value.revision === 'string' ? value.revision : null;
  return { entry: entry as Entry, revision };
}
/** A week's list label: the hours logged, or "Work journal" for weeks saved before hour tracking. */
function weekLabel(hours: Record<string, number> | undefined): string {
  return hours ? `${String(Object.values(hours).reduce((a, b) => a + b, 0))}h logged` : 'Work journal';
}
function Preview({ body }: { body: string }) {
  return <MarkdownPreview body={body} />;
}
function Transcribing({ label }: { label: string }) {
  return (
    <span className="inline-flex items-center gap-2 text-sm text-ink-60">
      <span className="size-1.5 animate-pulse rounded-full bg-accent" />
      {label}
    </span>
  );
}
export function WorkspaceEditor({ kind, initialId }: { kind: EntryKind; initialId?: string }) {
  const listFirst = kind === 'note' || kind === 'week' || kind === 'personal' || kind === 'run';
  const openedInitialEntry = useRef(false);
  const selectionRequest = useRef(0);
  const todoQueue = useRef<{ running: boolean; pending: NoteTodo[] | null; waiters: ((ok: boolean) => void)[] }>({
    running: false,
    pending: null,
    waiters: [],
  });
  const backButton = useRef<HTMLButtonElement>(null);
  const emptyThoughts = useRef<HTMLDivElement>(null);
  /** After a card delete: the thought whose card takes focus, '' for the empty state. */
  const focusAfterDelete = useRef<string | null>(null);
  const listPosition = useRef<{ scroll: number; focus: HTMLElement | null } | null>(null);
  const recovered = useRef(false);
  // Read after an await, where TypeScript would keep an earlier narrowing of recovered.current.
  const draftRecovered = () => recovered.current;
  const [entries, setEntries] = useState<Entry[] | null>(null);
  const [entry, setEntry] = useState<Entry | null>(null);
  const [baseRevision, setBaseRevision] = useState<string | null>(null);
  const [query, setQuery] = useState('');
  /** Notes only: the one topic shown, or null for all. */
  const [selectedTopic, setSelectedTopic] = useState<string | null>(null);
  const initializedTopics = useRef(false);
  const [preview, setPreview] = useState(false);
  const [editing, setEditing] = useState(false);
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [status, setStatus] = useState('');

  async function cancel() {
    const saved = entry && entries ? entries.find(item => entryId(item) === entryId(entry)) : null;
    setBusy(true);
    setError('');
    try {
      // List responses are summaries; restore the complete saved body and revision.
      const detail = saved ? ((await request(kind, 'GET', undefined, entryId(saved))) as EntryResult) : null;
      setEntry(detail?.entry ?? null);
      setBaseRevision(detail?.revision ?? null);
      setEditing(false);
      setDirty(false);
      setPreview(false);
      setStatus('Cancelled.');
      try {
        localStorage.removeItem(draftKey(kind));
      } catch {
        /* Optional storage. */
      }
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  async function load() {
    setError('');
    await fetchEntries();
  }
  /** Loads the list and, once, the entry the page asked for. load() also clears the error first. */
  async function fetchEntries() {
    try {
      const list = (await listEntries(kind)).map(item => item.entry);
      setEntries(list);
      const pathID =
        kind === 'note' && window.location.pathname.startsWith('/notes/')
          ? decodeURIComponent(window.location.pathname.slice('/notes/'.length))
          : null;
      const requested = [initialId, pathID, new URLSearchParams(window.location.search).get('id')].find(id => !!id);
      if (kind === 'note' && requested && !initializedTopics.current) {
        const linkedNote = list.find(note => entryId(note) === requested);
        if (linkedNote && 'topic' in linkedNote) setSelectedTopic(linkedNote.topic);
        initializedTopics.current = true;
      }
      if (requested && !openedInitialEntry.current && !recovered.current) {
        openedInitialEntry.current = true;
        const selection = ++selectionRequest.current;
        const found = (await request(kind, 'GET', undefined, requested).catch(() => null)) as EntryResult | null;
        // A draft can be recovered while the entry loads.
        if (selection !== selectionRequest.current || draftRecovered()) return;
        if (found) {
          setEntry(found.entry);
          setBaseRevision(found.revision);
        } else setError('Entry not found. Choose another entry or create a new one.');
      }
    } catch (e) {
      setError((e as Error).message);
    }
  }
  // Effect events: the list loads once on mount, not each time these functions are redefined.
  const loadFirst = useEffectEvent(() => {
    void fetchEntries();
  });
  const reload = useEffectEvent(() => {
    void load();
  });
  useEffect(() => {
    loadFirst();
    const refresh = () => {
      reload();
    };
    window.addEventListener('workspace-saved', refresh);
    return () => {
      window.removeEventListener('workspace-saved', refresh);
    };
  }, []);
  useEffect(() => {
    try {
      const saved = localStorage.getItem(draftKey(kind));
      if (saved) {
        const draft = savedDraft(JSON.parse(saved));
        if (draft) {
          recovered.current = true;
          setEntry(draft.entry);
          setBaseRevision(draft.revision);
          setEditing(true);
          setDirty(true);
          setStatus('Recovered your unsaved draft.');
        }
      }
    } catch {
      setStatus('Draft recovery is unavailable in this browser.');
    }
  }, [kind]);
  useEffect(() => {
    if (!dirty || !entry) return;
    const onLeave = (event: BeforeUnloadEvent) => {
      event.preventDefault();
    };
    window.addEventListener('beforeunload', onLeave);
    try {
      localStorage.setItem(draftKey(kind), JSON.stringify({ entry, revision: baseRevision }));
    } catch {
      setStatus('Local draft could not be saved. Keep this tab open until you save.');
    }
    return () => {
      window.removeEventListener('beforeunload', onLeave);
    };
  }, [entry, dirty, baseRevision, kind]);

  function choose(next: Entry, edit = false) {
    if (dirty && !window.confirm('Discard the unsaved draft and open this entry?')) return;
    if (listFirst && !entry)
      listPosition.current = {
        scroll: window.scrollY,
        focus: document.activeElement instanceof HTMLElement ? document.activeElement : null,
      };
    const selection = ++selectionRequest.current;
    try {
      localStorage.removeItem(draftKey(kind));
    } catch {
      /* Storage is optional. */
    }
    if (edit && !entries?.some(item => entryId(item) === entryId(next))) {
      setEntry(next);
      setBaseRevision(null);
    } else {
      void request(kind, 'GET', undefined, entryId(next))
        .then(value => {
          if (selection !== selectionRequest.current) return;
          const detail = value as EntryResult;
          setEntry(detail.entry);
          setBaseRevision(detail.revision);
        })
        .catch((e: unknown) => {
          setError(e instanceof Error ? e.message : 'Entry could not be loaded.');
        });
    }
    setEditing(edit);
    setDirty(false);
    setPreview(false);
    setStatus('');
    setError('');
  }
  function backToList() {
    if (dirty && !window.confirm('Discard the unsaved draft and return to the list?')) return;
    selectionRequest.current++;
    openedInitialEntry.current = true;
    setEntry(null);
    setBaseRevision(null);
    setEditing(false);
    setDirty(false);
    setPreview(false);
    setError('');
    setStatus('');
    try {
      localStorage.removeItem(draftKey(kind));
    } catch {
      /* Optional storage. */
    }
    const url = new URL(window.location.href);
    url.searchParams.delete('id');
    if (kind === 'note' && url.pathname.startsWith('/notes/')) url.pathname = '/notes';
    window.history.replaceState(window.history.state, '', url);
  }
  function change(patch: Partial<Entry>) {
    setEntry(previous => (previous ? ({ ...previous, ...patch } as Entry) : previous));
    setDirty(true);
    setStatus('Unsaved changes');
  }
  function create(bookType: BookType = 'book') {
    if (!entries) return;
    const id = crypto.randomUUID();
    if (kind === 'run')
      choose(
        {
          id,
          title: THOUGHT_PLACEHOLDER,
          runDate: localDate(),
          startedAt: new Date().toISOString(),
          tags: [],
          body: '',
        },
        true,
      );
    else if (kind === 'personal')
      choose({ id, title: '', date: localDate(), description: '', tags: [], body: '' }, true);
    else if (kind === 'note')
      choose({ id, title: '', topic: selectedTopic ?? 'General', description: '', tags: [], body: '' }, true);
    else if (kind === 'book')
      choose(
        {
          slug: id,
          title: '',
          authors: [],
          category: 'Computer Science',
          type: bookType,
          status: 'backlog',
          featured: false,
          priority: 'medium',
          tags: [],
          body:
            bookType === 'paper'
              ? '## Notes\n'
              : bookType === 'course'
                ? '## Modules\n\n- [ ] First module\n\n## Log\n'
                : '## Chapters\n\n- [ ] First chapter\n\n## Log\n',
        },
        true,
      );
    else if (kind === 'company')
      choose(
        {
          slug: id,
          title: '',
          category: 'Observability / Infra',
          type: 'company',
          url: '',
          status: 'not_started',
          featured: false,
          priority: 'medium',
          tags: [],
          body: '## Why\n\n## Steps\n\n- [ ] Identify one person at the company to connect with\n- [ ] Reach out and start building a relationship\n- [ ] Research team & open roles\n- [ ] Tailor resume/cover letter\n- [ ] Apply\n\n## Log\n',
        },
        true,
      );
    else if (kind === 'document') choose({ id, title: '', description: '', tags: [], body: '' }, true);
    else {
      const week = newWeek(localDate());
      choose(entries.find(w => 'dates' in w && w.dates === week.dates) ?? week, true);
    }
  }

  // ?new=1 (the Companies page's "+ Add company") opens a blank entry once the list has loaded,
  // unless a draft was recovered or ?id= asked for an entry.
  const openedNew = useRef(false);
  const openNew = useEffectEvent(() => {
    if (openedNew.current) return;
    openedNew.current = true;
    const url = new URL(window.location.href);
    if (url.searchParams.get('new') !== '1') return;
    // Drop the flag either way, so a later reload doesn't open another blank entry.
    url.searchParams.delete('new');
    window.history.replaceState(window.history.state, '', url);
    if (url.searchParams.get('id') || initialId || recovered.current || entry) return;
    create();
  });
  useEffect(() => {
    if (entries) openNew();
  }, [entries]);

  async function save() {
    if (!entry) return;
    setBusy(true);
    setError('');
    try {
      // A thought left untitled is named after its opening words, like transcribed ones.
      const input =
        'runDate' in entry && (!entry.title.trim() || isAutoTitle(entry.title))
          ? { ...entry, title: thoughtTitle(entry.body) || THOUGHT_PLACEHOLDER }
          : entry;
      const next = (await request(kind, 'POST', { entry: input, revision: baseRevision })) as EntryResult;
      const savedEntry = next.entry;
      setEntries((current: Entry[] | null) => [
        ...(current ?? []).filter(n => entryId(n) !== entryId(entry)),
        savedEntry,
      ]);
      setBaseRevision(next.revision);
      setDirty(false);
      setEditing(false);
      setEntry(savedEntry);
      try {
        localStorage.removeItem(draftKey(kind));
      } catch {
        /* Optional draft storage. */
      }
      setStatus('Saved.');
      window.dispatchEvent(new Event('workspace-saved'));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  /**
   * Todo changes while reading save at once without disabling the todo controls,
   * so keyboard focus survives. Changes made mid-save are queued and sent with
   * the revision the previous save returned.
   */
  async function saveTodos(todos: NoteTodo[]): Promise<boolean> {
    if (!entry || !('topic' in entry)) return false;
    setEntry(current => (current ? { ...current, todos } : current));
    const queue = todoQueue.current;
    queue.pending = todos;
    // Queued callers learn the outcome of the save that carries their change.
    if (queue.running) return new Promise(resolve => queue.waiters.push(resolve));
    queue.running = true;
    setBusy(true);
    setError('');
    let saved: Entry = entry;
    let revision = baseRevision;
    try {
      while (queue.pending) {
        const next = queue.pending;
        queue.pending = null;
        const result = (await request(kind, 'POST', { entry: { ...saved, todos: next }, revision })) as EntryResult;
        saved = result.entry;
        revision = result.revision;
        setBaseRevision(revision);
      }
      setEntry(saved);
      setEntries(current => [...(current ?? []).filter(item => entryId(item) !== entryId(saved)), saved]);
      setStatus('Saved.');
      window.dispatchEvent(new Event('workspace-saved'));
      queue.waiters.splice(0).forEach(resolve => {
        resolve(true);
      });
      return true;
    } catch (e) {
      queue.pending = null;
      setError((e as Error).message);
      // Reload the saved note so a conflict does not leave a stale revision behind.
      const detail = (await request(kind, 'GET', undefined, entryId(entry)).catch(() => null)) as EntryResult | null;
      if (detail) {
        setEntry(detail.entry);
        setBaseRevision(detail.revision);
      }
      queue.waiters.splice(0).forEach(resolve => {
        resolve(false);
      });
      return false;
    } finally {
      // Changes made during the failure reload were reverted with it.
      queue.pending = null;
      queue.running = false;
      setBusy(false);
    }
  }
  async function remove() {
    if (!entry || !window.confirm(`Delete ${entryTitle(entry)}? This cannot be undone.`)) return;
    setBusy(true);
    setError('');
    try {
      await request(kind, 'DELETE', { id: entryId(entry), revision: baseRevision });
      setEntries(current => (current ?? []).filter(item => entryId(item) !== entryId(entry)));
      if (listFirst) backToList();
      else {
        setEntry(null);
        setDirty(false);
      }
      setStatus('Deleted.');
      window.dispatchEvent(new Event('workspace-saved'));
      try {
        localStorage.removeItem(draftKey(kind));
      } catch {
        /* Optional draft storage. */
      }
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  /** Deletes a thought straight from its card, without opening it first. */
  async function removeThought(thought: RunningNote) {
    const index = filtered.findIndex(item => entryId(item) === thought.id);
    const at = (i: number) => (i >= 0 ? filtered.at(i) : undefined);
    const neighbour = at(index + 1) ?? at(index - 1);
    const deleted = () => {
      setEntries(current => (current ?? []).filter(item => entryId(item) !== thought.id));
      focusAfterDelete.current = neighbour ? entryId(neighbour) : '';
      setStatus('Deleted.');
      window.dispatchEvent(new Event('workspace-saved'));
    };
    // Cards hold list summaries and transcription can change the title and revision
    // after the list loaded, so confirm and delete against the latest saved thought.
    const latest = () =>
      request(kind, 'GET', undefined, thought.id).catch((e: unknown) => {
        if (httpStatus(e) === 404) return null;
        throw e;
      }) as Promise<EntryResult | null>;
    // Hold uploads while deleting so no take joins the thought between counting and
    // discarding its takes. Only the take already uploading is waited for.
    const sync = pauseSync();
    const discard = async (takes: QueuedClip[]) => {
      const kept = (await Promise.allSettled(takes.map(take => removeClip(take.clientId)))).filter(
        result => result.status === 'rejected',
      ).length;
      if (kept)
        setError(
          `Thought deleted, but ${String(kept)} unsent take${kept === 1 ? '' : 's'} could not be discarded from this device.`,
        );
    };
    setBusy(true);
    setError('');
    setStatus(sync.uploading ? 'Finishing the current upload…' : '');
    try {
      await sync.settled;
      setStatus('');
      let detail = await latest();
      if (!detail) {
        // Already deleted elsewhere: takes addressed to it could only fail to upload.
        const queued = await queuedClips().catch(() => [] as QueuedClip[]);
        await discard(takesForThought(queued, thought.id, [], 0));
        deleted();
        return;
      }
      const takes = await unsentTakes(thought.id);
      const title =
        'runDate' in detail.entry && !isAutoTitle(detail.entry.title)
          ? `"${detail.entry.title}"`
          : 'this untitled thought';
      const discarded = takes.length
        ? ` ${String(takes.length)} unsent take${takes.length === 1 ? '' : 's'} from this session will also be discarded.`
        : '';
      if (!window.confirm(`Delete ${title} and its recordings?${discarded} This cannot be undone.`)) return;
      for (let retried = false; detail; retried = true) {
        try {
          await request(kind, 'DELETE', { id: thought.id, revision: detail.revision });
          break;
        } catch (e) {
          if (httpStatus(e) === 404) break;
          if (httpStatus(e) !== 409) throw e;
          if (retried) throw new Error('This thought was just updated. Try deleting again.');
          detail = await latest();
        }
      }
      // Unsent takes would otherwise recreate the thought when they upload.
      await discard(takes);
      deleted();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
      sync.resume();
      // Upload the takes that were held back; the recorder reports any failure on its next retry.
      void syncClips(() => {
        /* The recorder counts its own queue. */
      }).catch(() => {
        /* The recorder reports upload failures on its next retry. */
      });
    }
  }
  /** Queued takes that would upload into this thought, found with the server's grouping window. */
  async function unsentTakes(noteId: string): Promise<QueuedClip[]> {
    const queued = await queuedClips().catch(() => [] as QueuedClip[]);
    if (!queued.length) return [];
    const response = await fetch(`/api/running/${encodeURIComponent(noteId)}/status`, { cache: 'no-store' });
    if (response.status === 401) signInAgain();
    // Without stored clips, only takes addressed to the thought would join it.
    if (response.status === 404) return takesForThought(queued, noteId, [], 0);
    const result = await readJSON(response, 'Could not check this thought for unsent takes. Please retry.');
    const groupWindowMs =
      typeof result === 'object' && result !== null && 'groupWindowMs' in result ? result.groupWindowMs : undefined;
    if (!response.ok || typeof groupWindowMs !== 'number')
      throw new Error(errorText(result) ?? 'Could not check this thought for unsent takes. Please retry.');
    return takesForThought(queued, noteId, clipTimes(result), groupWindowMs);
  }
  const loadedEntries = entries ?? [];
  const topics = kind === 'note' ? topicCounts(loadedEntries as Note[]).map(topic => topic.name) : [];
  const tagOptions = [...new Set(loadedEntries.flatMap(item => item.tags))].sort((a, b) => a.localeCompare(b));
  const filtered =
    kind === 'note'
      ? filterNotes(loadedEntries as Note[], selectedTopic, query)
      : [...loadedEntries]
          .filter(e =>
            kind === 'run'
              ? matchesThought(e as RunningNote, query)
              : `${entryTitle(e)} ${e.tags.join(' ')}`.toLowerCase().includes(query.toLowerCase()),
          )
          .sort((a, b) =>
            kind === 'run'
              ? ('startedAt' in b ? b.startedAt : '').localeCompare('startedAt' in a ? a.startedAt : '')
              : kind === 'personal'
                ? (('date' in b ? b.date : '') || '').localeCompare(('date' in a ? a.date : '') || '') ||
                  (b.updatedAt ?? '').localeCompare(a.updatedAt ?? '')
                : kind === 'week'
                  ? (b as JournalWeek).dates.localeCompare((a as JournalWeek).dates)
                  : (b.updatedAt ?? '').localeCompare(a.updatedAt ?? '') || entryTitle(a).localeCompare(entryTitle(b)),
          );

  const reading = listFirst && entry !== null;
  // A deleted or moved note can empty the chosen topic; back on the list, fall back to all notes.
  // Adjusted while rendering, so the emptied topic is never drawn.
  if (kind === 'note' && entries && !entry && selectedTopic !== null && !topics.includes(selectedTopic))
    setSelectedTopic(null);
  useEffect(() => {
    if (reading) {
      backButton.current?.focus();
      backButton.current?.scrollIntoView({ block: 'start' });
    } else if (listPosition.current) {
      listPosition.current.focus?.focus({ preventScroll: true });
      window.scrollTo(0, listPosition.current.scroll);
      listPosition.current = null;
    }
  }, [reading]);
  useEffect(() => {
    // Wait until the cards are enabled again; disabled buttons cannot take focus.
    const target = focusAfterDelete.current;
    if (target === null || busy) return;
    focusAfterDelete.current = null;
    (target
      ? document.querySelector<HTMLElement>(`[data-thought-open="${CSS.escape(target)}"]`)
      : emptyThoughts.current
    )?.focus();
  }, [entries, busy]);

  const notes = kind === 'note';
  const run = kind === 'run';
  const autoTitled = !!entry && 'runDate' in entry && isAutoTitle(entry.title);
  const Title = notes ? 'h1' : 'h2';
  const tagChip =
    'border border-solid border-ink-30 px-2 py-0.5 font-mono text-[10px] uppercase tracking-[0.08em] text-ink';
  const statusText =
    status ||
    (!entries
      ? error
        ? 'Content is unavailable. Use Reload latest to retry.'
        : 'Loading your content…'
      : notes || run
        ? ''
        : `${String(loadedEntries.length)} entries`);
  return (
    <section
      className={notes || run ? 'flex flex-col gap-5' : 'space-y-5'}
      data-thought-reading={run && reading ? '' : undefined}
    >
      {reading && (
        <div className="flex flex-wrap gap-2">
          <button ref={backButton} type="button" className={button} disabled={busy} onClick={backToList}>
            ← Back to {notes ? 'notes' : kind === 'run' ? 'audio thoughts' : 'journal'}
          </button>
          <button type="button" className={button} disabled={busy} onClick={() => void load()}>
            Reload latest
          </button>
        </div>
      )}
      {!notes && !run && (
        <div hidden={reading}>
          <div className="flex flex-wrap gap-2">
            {kind === 'book' ? (
              (['book', 'course', 'paper'] as const).map(type => (
                <button
                  key={type}
                  type="button"
                  className={primary}
                  disabled={!entries || busy}
                  onClick={() => {
                    create(type);
                  }}
                >
                  + New {type === 'course' ? 'video course' : type}
                </button>
              ))
            ) : (
              <button
                type="button"
                className={primary}
                disabled={!entries || busy}
                onClick={() => {
                  create();
                }}
              >
                {kind === 'week' ? '+ This week' : `+ New ${labels[kind]}`}
              </button>
            )}
            <a className={button} href="/api/export" download={`career-workspace-${localDate()}.json`}>
              Export all data
            </a>
            <button type="button" className={button} disabled={busy} onClick={() => void load()}>
              Reload latest
            </button>
          </div>
        </div>
      )}
      {error && (
        <div role="alert" className="border border-solid border-accent p-4 text-ink">
          {error}{' '}
          {error.includes('session') && (
            <a className="underline" href="/login">
              Sign in
            </a>
          )}
          {error.includes('changed') && (
            <p className="mt-2 text-sm">
              Copy your draft before reopening an entry. Reloading refreshes the list without replacing your draft.
            </p>
          )}
        </div>
      )}
      {/* Notes: an empty status line takes no room; the negative margin cancels its flex gap. */}
      <p role="status" className={`text-sm text-ink-60 ${notes || run ? 'empty:-mb-5' : ''}`}>
        {statusText}
      </p>
      {notes && (
        <div hidden={reading}>
          <NotesList
            notes={entries as Note[] | null}
            shown={filtered as Note[]}
            topic={selectedTopic}
            onTopic={setSelectedTopic}
            query={query}
            onQuery={setQuery}
            onOpen={choose}
            onCreate={() => {
              create();
            }}
            busy={busy}
            failed={!!error}
            onReload={() => void load()}
          />
        </div>
      )}
      {run && (
        <AudioThoughts
          thoughts={entries as RunningNote[] | null}
          shown={filtered as RunningNote[]}
          query={query}
          onQuery={setQuery}
          onOpen={choose}
          onDelete={thought => void removeThought(thought)}
          onCreate={() => {
            create();
          }}
          busy={busy}
          failed={!!error}
          onReload={() => void load()}
          reading={reading}
          emptyRef={emptyThoughts}
          recorder={<RunningRecorder />}
        />
      )}
      {!notes && !run && (
        <div hidden={reading} className="space-y-5">
          <label className="block text-sm text-ink-60">
            Search {kind === 'week' ? 'journal' : `${labels[kind]} entries`}
            <input
              className={`${field} mt-1`}
              type="search"
              value={query}
              onChange={e => {
                setQuery(e.target.value);
              }}
              placeholder="Search titles, tags, and content"
            />
          </label>
        </div>
      )}
      {(!run || entry) && (
        <div className={listFirst ? 'space-y-5' : 'grid gap-5 md:grid-cols-[220px_minmax(0,1fr)]'}>
          {!notes && !run && (
            <nav
              hidden={reading}
              aria-label={`${labels[kind]} entries`}
              className={listFirst ? 'space-y-2' : 'max-h-72 overflow-y-auto space-y-2 md:max-h-[700px]'}
            >
              {entries && filtered.length === 0 && <p className="text-sm text-ink-60">No matching entries.</p>}
              {filtered.map(item => (
                <button
                  type="button"
                  disabled={busy}
                  key={entryId(item)}
                  onClick={() => {
                    choose(item);
                  }}
                  aria-current={entry && entryId(entry) === entryId(item) ? 'true' : undefined}
                  className={`w-full border border-solid p-3 text-left text-ink ${entry && entryId(entry) === entryId(item) ? 'border-ink bg-ink-07' : 'border-ink-14 hover:bg-ink-05'}`}
                >
                  <span className="block text-sm font-medium">{entryTitle(item)}</span>
                  <span className="mt-1 block text-xs text-ink-60">
                    {'week' in item
                      ? weekLabel(item.hours)
                      : 'status' in item
                        ? item.status.replaceAll('_', ' ')
                        : 'description' in item
                          ? item.description
                          : 'runDate' in item
                            ? item.runDate
                            : ''}
                  </span>
                </button>
              ))}
            </nav>
          )}
          {entry && (
            <div
              className={`order-first min-w-0 md:order-last ${notes || run ? 'max-w-[920px]' : 'border border-solid border-ink-14 p-4 sm:p-5'}`}
            >
              {editing ? (
                <form
                  onSubmit={e => {
                    e.preventDefault();
                    void save();
                  }}
                  className="space-y-4"
                >
                  <fieldset disabled={busy} className="space-y-4 disabled:opacity-60">
                    <EntryFields entry={entry} change={change} topics={topics} />
                    {(kind === 'book' || kind === 'company') && (
                      <EntryChecklist
                        body={entry.body}
                        onChange={body => {
                          change({ body });
                        }}
                      />
                    )}
                    <TagInput
                      value={entry.tags}
                      options={tagOptions}
                      onChange={tags => {
                        change({ tags });
                      }}
                    />
                    {'topic' in entry && (
                      <NoteTodos
                        todos={entry.todos ?? []}
                        onChange={todos => {
                          change({ todos });
                        }}
                      />
                    )}
                    <div className="flex gap-2">
                      <button
                        type="button"
                        className={toggle}
                        aria-pressed={!preview}
                        onClick={() => {
                          setPreview(false);
                        }}
                      >
                        Write
                      </button>
                      <button
                        type="button"
                        className={toggle}
                        aria-pressed={preview}
                        onClick={() => {
                          setPreview(true);
                        }}
                      >
                        Preview
                      </button>
                    </div>
                    {preview ? (
                      <div className="min-h-72 border border-solid border-ink-14 p-4">
                        <Preview body={entry.body} />
                      </div>
                    ) : (
                      <label className="block text-sm">
                        Markdown
                        <textarea
                          className={`${field} mt-1 min-h-80 font-mono text-sm`}
                          maxLength={100000}
                          value={entry.body}
                          onChange={e => {
                            change({ body: e.target.value });
                          }}
                          placeholder={
                            kind === 'run'
                              ? 'Transcripts land here as each take is processed. Add your own notes around them.'
                              : 'Write your thoughts. Markdown, lists, links, and code blocks are welcome.'
                          }
                        />
                      </label>
                    )}
                    <div className="flex flex-wrap gap-2">
                      <button className={primary} type="submit">
                        {busy ? 'Saving…' : 'Save'}
                      </button>
                      <button className={button} type="button" onClick={() => void cancel()}>
                        Cancel
                      </button>
                    </div>
                  </fieldset>
                </form>
              ) : (
                <div className="space-y-4">
                  {'topic' in entry && (
                    <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
                      <Label>{entry.topic}</Label>
                      {noteCardDate(entry.updatedAt) && (
                        <span className="font-mono text-[10px] text-ink-60">
                          Edited {noteCardDate(entry.updatedAt)}
                        </span>
                      )}
                      <span className="font-mono text-[10px] text-ink-60">
                        {noteStats(entry).words.toLocaleString()} words
                      </span>
                    </div>
                  )}
                  <div className="flex flex-wrap items-start justify-between gap-3">
                    <Title
                      className={`m-0 font-extralight ${notes ? '!text-[40px] !leading-[1] md:!text-[52px] md:!leading-[0.95]' : 'text-[28px] leading-tight'} ${autoTitled ? 'text-ink-60 italic' : ''}`}
                    >
                      {autoTitled ? 'Untitled thought' : entryTitle(entry)}
                    </Title>
                    <div className="flex gap-2">
                      <button
                        type="button"
                        className={button}
                        disabled={busy}
                        onClick={() => {
                          setEditing(true);
                        }}
                      >
                        Edit
                      </button>
                      {!(kind === 'document' && ['index', '2026/career-study-plan'].includes(entryId(entry))) && (
                        <button type="button" className={danger} disabled={busy} onClick={() => void remove()}>
                          Delete
                        </button>
                      )}
                    </div>
                  </div>
                  {'topic' in entry && entry.description && (
                    <p className="text-base font-light text-ink-60">{entry.description}</p>
                  )}
                  {kind === 'document' && (
                    <a
                      className="inline-block text-sm text-ink underline"
                      href={`/documents/${entryId(entry).split('/').map(encodeURIComponent).join('/')}`}
                    >
                      Open page →
                    </a>
                  )}
                  {entry.tags.length > 0 && (
                    <div className="flex flex-wrap gap-2">
                      {entry.tags.map(tag => (
                        <span key={tag} className={tagChip}>
                          {tag}
                        </span>
                      ))}
                    </div>
                  )}
                  {'topic' in entry && <NoteTodos todos={entry.todos ?? []} onChange={saveTodos} />}
                  {'status' in entry && (
                    <p className="text-sm text-ink-60">
                      {entry.status.replaceAll('_', ' ')} · {entry.priority} priority
                    </p>
                  )}
                  {'date' in entry && <p className="text-sm text-ink-60">{entry.date || 'Undated background'}</p>}
                  {'startedAt' in entry && <p className="text-sm text-ink-60">{thoughtDate(entry.startedAt)}</p>}
                  {'runDate' in entry && !entry.body.trim() ? (
                    <div className="border border-dashed border-ink-30 px-6 py-8 text-center">
                      <Transcribing label="The transcript appears here once your homelab finishes the take." />
                    </div>
                  ) : (
                    <Preview body={'topic' in entry ? withoutTitleHeading(entry.body, entry.title) : entry.body} />
                  )}
                </div>
              )}
              {kind === 'run' && baseRevision && <RunningClips noteId={entryId(entry)} />}
            </div>
          )}
        </div>
      )}
    </section>
  );
}

/** Adds text under the date's day heading in that week's work journal, creating the week if needed. */
export async function appendToWorkJournal(date: string, text: string) {
  const candidate = newWeek(date);
  const summary = (await listEntries('week')).find(
    item => 'dates' in item.entry && item.entry.dates === candidate.dates,
  );
  const detail = summary ? ((await request('week', 'GET', undefined, entryId(summary.entry))) as EntryResult) : null;
  const week = (detail?.entry as JournalWeek | undefined) ?? candidate;
  await request('week', 'POST', {
    revision: detail?.revision ?? null,
    entry: { ...week, body: appendDailyEntry(week.body, date, text) },
  });
  window.dispatchEvent(new Event('workspace-saved'));
}
export function QuickJournal({ returnTo }: { returnTo?: string } = {}) {
  const [date, setDate] = useState('');
  const [body, setBody] = useState('');
  const [preview, setPreview] = useState(false);
  const [busy, setBusy] = useState(false);
  const [ready, setReady] = useState(false);
  const [status, setStatus] = useState('');
  const [error, setError] = useState('');
  useEffect(() => {
    setDate(localDate());
    try {
      const raw = localStorage.getItem(draftKey('quick'));
      if (raw) {
        const draft: unknown = JSON.parse(raw);
        if (
          typeof draft === 'object' &&
          draft !== null &&
          'body' in draft &&
          'date' in draft &&
          typeof draft.body === 'string' &&
          typeof draft.date === 'string'
        ) {
          setBody(draft.body);
          setDate(draft.date);
          setStatus('Recovered your unsaved draft.');
        }
      }
    } catch {
      /* Draft recovery is optional. */
    }
    setReady(true);
  }, []);
  useEffect(() => {
    if (!ready) return;
    try {
      if (body) localStorage.setItem(draftKey('quick'), JSON.stringify({ date, body }));
      else localStorage.removeItem(draftKey('quick'));
    } catch {
      setStatus('Local draft recovery unavailable. Keep this tab open until you save.');
    }
  }, [body, date, ready]);
  async function save() {
    setBusy(true);
    setError('');
    setStatus('');
    let leaving = false;
    try {
      await appendToWorkJournal(date, body);
      setBody('');
      setPreview(false);
      setStatus('Saved to your journal.');
      if (returnTo) {
        try {
          localStorage.removeItem(draftKey('quick'));
        } catch {
          /* Draft recovery is optional. */
        }
        // Keep the form disabled while the browser navigates away.
        leaving = true;
        window.location.assign(returnTo);
      }
    } catch (e) {
      setError((e as Error).message);
    } finally {
      if (!leaving) setBusy(false);
    }
  }
  const discard = () => {
    if (returnTo && body.trim() && !window.confirm('Discard this unsaved entry?')) return;
    setBody('');
    setDate(localDate());
    setPreview(false);
    setError('');
    setStatus('Cancelled.');
    if (returnTo) {
      try {
        localStorage.removeItem(draftKey('quick'));
      } catch {
        /* Draft recovery is optional. */
      }
      window.location.assign(returnTo);
    }
  };
  return (
    <section className="mt-8 flex flex-col gap-5">
      {!returnTo && (
        <div className="flex flex-wrap items-end justify-between gap-2">
          <div>
            <h2 className="ui-section-header__title">A moment to reflect</h2>
            <p className="m-0 mt-1 text-sm font-light text-ink-60">What did you learn, finish, or get stuck on?</p>
          </div>
          <a className="ui-label py-2 hover:text-ink" href="/journal">
            Open journal →
          </a>
        </div>
      )}
      <form
        onSubmit={e => {
          e.preventDefault();
          void save();
        }}
        className="flex flex-col gap-5"
      >
        <fieldset
          disabled={busy || !ready}
          className="m-0 flex min-w-0 flex-col gap-5 border-0 p-0 disabled:opacity-60"
        >
          <div className="flex flex-wrap items-end justify-between gap-3">
            <label className="ui-field w-full sm:w-56">
              <span className="ui-label">Entry date</span>
              <input
                type="date"
                required
                min="2026-04-20"
                max="2199-12-31"
                className="ui-field__input"
                value={date}
                onChange={e => {
                  setDate(e.target.value);
                }}
              />
            </label>
            <Button
              size="sm"
              aria-pressed={preview}
              onClick={() => {
                setPreview(!preview);
              }}
            >
              {preview ? 'Write' : 'Markdown preview'}
            </Button>
          </div>
          {preview ? (
            <div className="min-h-48 border border-ink-30 p-4">
              <Preview body={body} />
            </div>
          ) : (
            <textarea
              aria-label="Journal entry in Markdown"
              className="min-h-64 w-full resize-y border border-ink-30 bg-transparent p-3 text-[16px] font-light leading-relaxed text-ink placeholder:text-ink-60 focus:border-ink"
              required
              maxLength={50000}
              placeholder={'Today I learned…'}
              value={body}
              onChange={e => {
                setBody(e.target.value);
                setStatus('');
              }}
            />
          )}
          <div className="flex flex-wrap gap-2">
            <Button variant="primary" type="submit" disabled={!body.trim()}>
              {busy ? 'Saving…' : 'Save entry'}
            </Button>
            <Button onClick={discard}>Cancel</Button>
          </div>
        </fieldset>
      </form>
      {error && (
        <p role="alert" className="m-0 border border-accent p-3 text-sm">
          {error}{' '}
          {error.includes('session') && (
            <a href="/login" className="underline">
              Sign in
            </a>
          )}
        </p>
      )}
      <p role="status" className="m-0 font-mono text-xs text-ink-60">
        {status}
      </p>
    </section>
  );
}
