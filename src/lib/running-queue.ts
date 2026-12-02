import { readJSON } from './http.ts';

const INVALID_ACKNOWLEDGEMENT = 'Upload acknowledgement invalid; audio remains on this device.';

export interface QueuedClip {
  clientId: string;
  audio: Blob;
  recordedAt: string;
  durationMs: number;
  noteId?: string;
}
function isQueuedClip(value: unknown): value is QueuedClip {
  return (
    typeof value === 'object' &&
    value !== null &&
    'clientId' in value &&
    typeof value.clientId === 'string' &&
    'audio' in value &&
    value.audio instanceof Blob &&
    'recordedAt' in value &&
    typeof value.recordedAt === 'string' &&
    'durationMs' in value &&
    typeof value.durationMs === 'number' &&
    (!('noteId' in value) || value.noteId === undefined || typeof value.noteId === 'string')
  );
}
/** The stored clip, or undefined (with a warning naming it, never its audio) when the record is unreadable. */
function storedClip(value: unknown): QueuedClip | undefined {
  if (isQueuedClip(value)) return value;
  const record = typeof value === 'object' && value !== null ? value : undefined;
  const clientId: unknown = record ? Reflect.get(record, 'clientId') : undefined;
  console.warn('Skipping an unreadable clip in local audio storage.', {
    clientId: typeof clientId === 'string' ? clientId : undefined,
    fields: record ? Object.keys(record) : typeof value,
  });
  return undefined;
}
/** A non-empty string property of a parsed JSON body, if it has one. */
function textField(body: unknown, key: string): string | undefined {
  if (typeof body !== 'object' || body === null) return undefined;
  const value: unknown = Reflect.get(body, key);
  return typeof value === 'string' && value !== '' ? value : undefined;
}
// Keep the audio in durable browser storage until the server acknowledges its UUID.
function database(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open('career-running-clips-v1', 1);
    request.onupgradeneeded = () => {
      request.result.createObjectStore('clips', { keyPath: 'clientId' });
    };
    request.onsuccess = () => {
      resolve(request.result);
    };
    request.onerror = () => {
      reject(request.error ?? new Error('Local audio storage failed'));
    };
  });
}
async function transaction<T>(
  mode: IDBTransactionMode,
  operation: (store: IDBObjectStore) => IDBRequest<T>,
): Promise<T> {
  const db = await database();
  return new Promise((resolve, reject) => {
    const tx = db.transaction('clips', mode);
    const req = operation(tx.objectStore('clips'));
    tx.oncomplete = () => {
      db.close();
      resolve(req.result);
    };
    tx.onerror = tx.onabort = () => {
      db.close();
      reject(tx.error ?? req.error ?? new Error('Local audio storage failed'));
    };
  });
}
export const enqueueClip = (clip: QueuedClip) => transaction('readwrite', s => s.put(clip));
export const queuedClips = async (): Promise<QueuedClip[]> => {
  const stored: unknown[] = await transaction<unknown[]>('readonly', s => s.getAll());
  return stored.flatMap(value => storedClip(value) ?? []);
};
export const removeClip = (id: string) => transaction('readwrite', s => s.delete(id));
const queuedClip = async (id: string): Promise<QueuedClip | undefined> => {
  const stored = await transaction<unknown>('readonly', s => s.get(id));
  return stored === undefined ? undefined : storedClip(stored);
};
/**
 * Unsent takes that would land in a thought once uploaded: those addressed to it,
 * and unaddressed ones the server would group into it. The server groups each take
 * with the nearest clip in the window, including takes from the same backlog, so a
 * matched take pulls in further takes within the window of it.
 */
export function takesForThought(
  queued: QueuedClip[],
  noteId: string,
  clipTimes: string[],
  windowMs: number,
): QueuedClip[] {
  const times = clipTimes.map(t => Date.parse(t)).filter(t => !Number.isNaN(t));
  const matched = new Set(queued.filter(clip => clip.noteId === noteId));
  for (let grew = true; grew;) {
    grew = false;
    for (const clip of queued) {
      const at = Date.parse(clip.recordedAt);
      if (clip.noteId || matched.has(clip) || Number.isNaN(at) || !times.some(t => Math.abs(at - t) <= windowMs))
        continue;
      matched.add(clip);
      times.push(at);
      grew = true;
    }
  }
  return queued.filter(clip => matched.has(clip));
}
// Sync state is module-level: RunningRecorder and WorkspaceEditor must share this one
// module instance (one bundle per page) for pausing to stop the recorder's uploads.
let syncing: Promise<void> | undefined;
let uploading: Promise<void> | undefined;
let pauses = 0;
/**
 * Stops syncing before its next take, leaving the rest queued, and blocks new syncs
 * until resumed. `settled` waits only for the take being uploaded right now.
 */
export function pauseSync(): { uploading: boolean; settled: Promise<void>; resume: () => void } {
  pauses++;
  let resumed = false;
  return {
    uploading: !!uploading,
    settled: (uploading ?? Promise.resolve()).catch(() => {
      // The sync loop reports upload failures; waiting here only needs the take to settle.
    }),
    resume: () => {
      if (!resumed) {
        resumed = true;
        pauses--;
      }
    },
  };
}
async function uploadTake(clip: QueuedClip, onChange: () => void) {
  const form = new FormData();
  form.set('audio', clip.audio, 'recording');
  form.set('clientId', clip.clientId);
  form.set('recordedAt', clip.recordedAt);
  form.set('durationMs', String(clip.durationMs));
  if (clip.noteId) form.set('noteId', clip.noteId);
  const response = await fetch('/api/running/clips', {
    method: 'POST',
    body: form,
    redirect: 'error',
    signal: AbortSignal.timeout(180000),
  });
  const body = await readJSON(response, INVALID_ACKNOWLEDGEMENT);
  if (!response.ok)
    throw new Error(
      response.status === 401
        ? 'Sign in to upload saved clips.'
        : (textField(body, 'error') ?? 'Upload failed; audio remains on this device.'),
    );
  if (textField(body, 'clipId') !== clip.clientId || !textField(body, 'noteId'))
    throw new Error(INVALID_ACKNOWLEDGEMENT);
  await removeClip(clip.clientId);
  onChange();
  window.dispatchEvent(new Event('workspace-saved'));
}
export function syncClips(onChange: () => void): Promise<void> {
  if (syncing) return syncing;
  if (pauses) return Promise.resolve();
  syncing = (async () => {
    const snapshot = (await queuedClips()).sort((a, b) => a.recordedAt.localeCompare(b.recordedAt));
    for (const { clientId } of snapshot) {
      // Re-read each take: deleting its thought may have discarded it since the snapshot.
      const clip = await queuedClip(clientId);
      if (pauses) return;
      if (!clip) continue;
      uploading = uploadTake(clip, onChange);
      try {
        await uploading;
      } finally {
        uploading = undefined;
      }
    }
  })().finally(() => {
    syncing = undefined;
  });
  return syncing;
}
