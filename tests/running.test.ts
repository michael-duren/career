import test from 'node:test';
import assert from 'node:assert/strict';
import { indexedDB } from 'fake-indexeddb';
import {
  enqueueClip,
  queuedClips,
  removeClip,
  pauseSync,
  syncClips,
  takesForThought,
  type QueuedClip,
} from '../src/lib/running-queue.ts';
import { agentContext, journalMarkdown } from '../src/lib/agent-context.ts';
import { careerEntries } from '../src/lib/mcp-server.ts';
import type { Workspace } from '../src/lib/workspace.ts';
import { defined } from './defined.ts';

const noChange = () => {
  // These tests read the queue directly instead of listening for changes.
};
// The clientId field of an upload's form body.
const uploadedId = (init: RequestInit | undefined) => {
  const body = init?.body;
  const value = body instanceof FormData ? body.get('clientId') : null;
  return typeof value === 'string' ? value : '';
};
type CacheRequest = string | { url: string };

void test('three offline clips survive failed and lost-response uploads, replay once by UUID', async () => {
  Object.defineProperty(globalThis, 'indexedDB', { value: indexedDB, configurable: true });
  Object.defineProperty(globalThis, 'window', { value: new EventTarget(), configurable: true });
  const original = globalThis.fetch;
  try {
    for (let i = 0; i < 3; i++)
      await enqueueClip({
        clientId: `clip-${String(i)}`,
        recordedAt: `2026-09-19T10:0${String(i)}:00Z`,
        durationMs: 1000,
        audio: new Blob(['audio'], { type: 'audio/webm' }),
      });
    globalThis.fetch = () => Promise.reject(new Error('offline'));
    await assert.rejects(syncClips(noChange), /offline/);
    assert.equal((await queuedClips()).length, 3);
    globalThis.fetch = () => Promise.resolve(new Response('<html>login</html>', { status: 200 }));
    await assert.rejects(syncClips(noChange));
    assert.equal((await queuedClips()).length, 3, 'unverified successful response must retain audio');
    const stored = new Map<string, Blob>();
    let lostResponse = true;
    globalThis.fetch = (_url, init) => {
      const form = init?.body as FormData,
        id = uploadedId(init);
      stored.set(id, form.get('audio') as Blob);
      if (lostResponse) {
        lostResponse = false;
        return Promise.reject(new Error('response lost'));
      }
      return Promise.resolve(new Response(JSON.stringify({ clipId: id, noteId: 'run-one' }), { status: 200 }));
    };
    await assert.rejects(syncClips(noChange), /response lost/);
    assert.equal((await queuedClips()).length, 3);
    await Promise.all([syncClips(noChange), syncClips(noChange)]);
    assert.equal((await queuedClips()).length, 0);
    assert.equal(stored.size, 3);
    assert.equal(await defined(stored.get('clip-0')).text(), 'audio');
  } finally {
    globalThis.fetch = original;
  }
});

void test('deleting a thought finds unsent takes the server would group into it', () => {
  const take = (clientId: string, recordedAt: string, noteId?: string): QueuedClip => ({
    clientId,
    recordedAt,
    ...(noteId === undefined ? {} : { noteId }),
    durationMs: 1000,
    audio: new Blob(['a']),
  });
  const window = 90 * 60 * 1000;
  const queued = [
    take('near', '2026-09-19T11:30:00Z'),
    take('edge', '2026-09-19T08:30:00Z'),
    take('far', '2026-09-19T13:00:01Z'),
    take('addressed', '2026-09-20T10:00:00Z', 'run-one'),
    take('other-note', '2026-09-19T10:05:00Z', 'run-two'),
    take('bad-time', 'not a date'),
  ];
  const ids = (clips: QueuedClip[]) => clips.map(c => c.clientId).sort();
  assert.deepEqual(ids(takesForThought(queued, 'run-one', ['2026-09-19T10:00:00Z', '2026-09-19T11:30:00Z'], window)), [
    'addressed',
    'edge',
    'near',
  ]);
  assert.deepEqual(
    ids(takesForThought(queued, 'run-one', [], window)),
    ['addressed'],
    'a typed thought only owns addressed takes',
  );
  const chained = [
    take('a', '2026-09-19T11:20:00Z'),
    take('b', '2026-09-19T12:30:00Z'),
    take('c', '2026-09-19T14:01:00Z'),
  ];
  assert.deepEqual(
    ids(takesForThought(chained, 'run-one', ['2026-09-19T10:00:00Z'], window)),
    ['a', 'b'],
    'takes chain through earlier backlog takes, like server grouping',
  );
});

void test('a take discarded while a sync is running is not uploaded', async () => {
  Object.defineProperty(globalThis, 'indexedDB', { value: indexedDB, configurable: true });
  Object.defineProperty(globalThis, 'window', { value: new EventTarget(), configurable: true });
  const original = globalThis.fetch;
  try {
    for (const clip of await queuedClips()) await removeClip(clip.clientId);
    await enqueueClip({
      clientId: 'kept',
      recordedAt: '2026-09-19T10:00:00Z',
      durationMs: 1000,
      audio: new Blob(['a'], { type: 'audio/webm' }),
    });
    await enqueueClip({
      clientId: 'discarded',
      recordedAt: '2026-09-19T10:05:00Z',
      durationMs: 1000,
      audio: new Blob(['a'], { type: 'audio/webm' }),
    });
    const uploaded: string[] = [];
    globalThis.fetch = async (_url, init) => {
      const id = uploadedId(init);
      uploaded.push(id);
      // The thought is deleted while the first take uploads.
      await removeClip('discarded');
      return new Response(JSON.stringify({ clipId: id, noteId: 'run-one' }), { status: 200 });
    };
    await syncClips(noChange);
    assert.deepEqual(uploaded, ['kept']);
    assert.equal((await queuedClips()).length, 0);
  } finally {
    globalThis.fetch = original;
  }
});

void test('pausing sync waits only for the take in flight, holds the rest until resumed', async () => {
  Object.defineProperty(globalThis, 'indexedDB', { value: indexedDB, configurable: true });
  Object.defineProperty(globalThis, 'window', { value: new EventTarget(), configurable: true });
  const original = globalThis.fetch;
  try {
    for (const clip of await queuedClips()) await removeClip(clip.clientId);
    for (let i = 0; i < 3; i++)
      await enqueueClip({
        clientId: `take-${String(i)}`,
        recordedAt: `2026-09-19T10:0${String(i)}:00Z`,
        durationMs: 1000,
        audio: new Blob(['a'], { type: 'audio/webm' }),
      });
    const uploaded: string[] = [];
    let release!: () => void, started!: () => void;
    const inFlight = new Promise<void>(resolve => {
      started = resolve;
    });
    globalThis.fetch = async (_url, init) => {
      const id = uploadedId(init);
      uploaded.push(id);
      if (id === 'take-0') {
        started();
        await new Promise<void>(resolve => {
          release = resolve;
        });
      }
      return new Response(JSON.stringify({ clipId: id, noteId: 'run-one' }), { status: 200 });
    };
    const running = syncClips(noChange);
    await inFlight;
    const pause = pauseSync();
    assert.equal(pause.uploading, true);
    let settled = false;
    void pause.settled.then(() => {
      settled = true;
    });
    await new Promise(resolve => setTimeout(resolve, 10));
    assert.equal(settled, false, 'waits for the take being uploaded');
    release();
    await pause.settled;
    await running;
    assert.deepEqual(uploaded, ['take-0'], 'stops before the next take');
    await syncClips(noChange);
    assert.deepEqual(uploaded, ['take-0'], 'a retry while paused uploads nothing');
    assert.equal((await queuedClips()).length, 2);
    const idle = pauseSync();
    assert.equal(idle.uploading, false);
    pause.resume();
    pause.resume();
    await syncClips(noChange);
    assert.deepEqual(uploaded, ['take-0'], 'still paused by the second holder; double resume counts once');
    idle.resume();
    await syncClips(noChange);
    assert.deepEqual(uploaded, ['take-0', 'take-1', 'take-2']);
    assert.equal((await queuedClips()).length, 0);
  } finally {
    globalThis.fetch = original;
  }
});

void test('an unreadable stored record is skipped and the valid clips are still returned', async () => {
  Object.defineProperty(globalThis, 'indexedDB', { value: indexedDB, configurable: true });
  const originalWarn = console.warn;
  const warnings: unknown[][] = [];
  console.warn = (...args: unknown[]) => {
    warnings.push(args);
  };
  try {
    for (const clip of await queuedClips()) await removeClip(clip.clientId);
    await new Promise<void>((resolve, reject) => {
      const open = indexedDB.open('career-running-clips-v1', 1);
      open.onerror = () => {
        reject(open.error ?? new Error('open failed'));
      };
      open.onsuccess = () => {
        const db = open.result;
        const tx = db.transaction('clips', 'readwrite');
        // QueuedClip cannot hold an explicit undefined noteId (exactOptionalPropertyTypes), but a stored record can.
        tx.objectStore('clips').put({
          clientId: 'valid',
          recordedAt: '2026-09-19T10:00:00Z',
          durationMs: 1000,
          noteId: undefined,
          audio: new Blob(['a'], { type: 'audio/webm' }),
        });
        tx.objectStore('clips').put({ clientId: 'malformed', recordedAt: 5 });
        tx.oncomplete = () => {
          db.close();
          resolve();
        };
        tx.onerror = () => {
          reject(tx.error ?? new Error('put failed'));
        };
      };
    });
    assert.deepEqual(
      (await queuedClips()).map(clip => clip.clientId),
      ['valid'],
    );
    assert.equal(warnings.length, 1);
    assert.deepEqual(warnings[0]?.[1], { clientId: 'malformed', fields: ['clientId', 'recordedAt'] });
  } finally {
    console.warn = originalWarn;
    await removeClip('malformed');
    await removeClip('valid');
  }
});

void test('running notes explicitly opt in to agent and MCP context', () => {
  const data: Workspace = {
    version: 2,
    notes: [],
    weeks: [],
    books: [],
    companies: [],
    documents: [],
    runningNotes: [
      {
        id: 'run-one',
        title: 'Morning run',
        runDate: '2026-09-19',
        startedAt: '2026-09-19T10:00:00Z',
        tags: [],
        body: 'Private running thoughts',
      },
    ],
  };
  assert.equal(data.notes.length, 0);
  assert.equal(JSON.stringify(agentContext({ data, revision: null })).includes('Private running'), false);
  assert.equal(
    careerEntries({ data, revision: null }).some(e => e.kind === 'running'),
    false,
  );
  assert.equal(careerEntries({ data, revision: null }, 'running').length, 1);
  assert.match(journalMarkdown(data, 'running'), /Private running thoughts/);
});

void test('service worker caches only data-free audio thoughts shell and public assets; private APIs stay network-only', async () => {
  const { readFile } = await import('node:fs/promises');
  const { runInNewContext } = await import('node:vm');
  const listeners: Record<string, (event: unknown) => void> = {};
  const stored = new Map<string, Response>();
  const key = (request: CacheRequest) => (typeof request === 'string' ? request : new URL(request.url).pathname);
  let offline = false,
    loginRedirect = false;
  runInNewContext(await readFile(new URL('../public/sw.js', import.meta.url), 'utf8'), {
    URL,
    Response,
    self: {
      location: { origin: 'https://career.example' },
      addEventListener: (name: string, fn: (event: unknown) => void) => {
        listeners[name] = fn;
      },
    },
    caches: {
      open: () =>
        Promise.resolve({
          put: (request: CacheRequest, response: Response) => Promise.resolve(stored.set(key(request), response)),
        }),
      match: (request: CacheRequest) => Promise.resolve(stored.get(key(request))),
    },
    fetch: (request: { url: string }) => {
      if (offline) return Promise.reject(new Error('offline'));
      const response = new Response('data-free shell');
      Object.defineProperty(response, 'url', { value: loginRedirect ? 'https://career.example/login' : request.url });
      Object.defineProperty(response, 'redirected', { value: loginRedirect });
      return Promise.resolve(response);
    },
  });
  const fetchEvent = (path: string, mode = 'navigate') => {
    let result: Promise<Response> | undefined;
    defined(listeners.fetch)({
      request: { url: `https://career.example${path}`, method: 'GET', mode },
      respondWith: (promise: Promise<Response>) => {
        result = promise;
      },
    });
    return result;
  };
  assert.equal(fetchEvent('/api/running/run/status', 'cors'), undefined);
  assert.equal(fetchEvent('/api/running/clips/run/clip/audio', 'cors'), undefined);
  await fetchEvent('/journal');
  assert.equal(stored.has('/journal'), false);
  loginRedirect = true;
  await fetchEvent('/audio-thoughts');
  assert.equal(stored.has('/audio-thoughts'), false);
  loginRedirect = false;
  await fetchEvent('/audio-thoughts?id=run');
  assert.equal(stored.has('/audio-thoughts'), true);
  offline = true;
  const cachedShell = defined(await fetchEvent('/audio-thoughts'));
  assert.equal(await cachedShell.clone().text(), 'data-free shell');
  assert.equal(await defined(await fetchEvent('/running')).text(), 'data-free shell');
});

void test('service worker upgrade carries the pre-rename recorder shell and its assets into the new cache', async () => {
  const { readFile } = await import('node:fs/promises');
  const { runInNewContext } = await import('node:vm');
  const origin = 'https://career.example',
    stores = new Map<string, Map<string, string>>(),
    listeners: Record<string, (event: unknown) => void> = {};
  const key = (request: CacheRequest) => new URL(typeof request === 'string' ? request : request.url, origin).pathname;
  const open = (name: string) => {
    if (!stores.has(name)) stores.set(name, new Map());
    const entries = defined(stores.get(name));
    return Promise.resolve({
      put: (request: CacheRequest, value: string) => {
        entries.set(key(request), value);
        return Promise.resolve();
      },
      match: (request: CacheRequest) => Promise.resolve(entries.get(key(request))),
      keys: () => Promise.resolve([...entries.keys()].map(path => ({ url: origin + path }))),
    });
  };
  runInNewContext(await readFile(new URL('../public/sw.js', import.meta.url), 'utf8'), {
    URL,
    self: {
      location: { origin },
      clients: { claim: () => Promise.resolve() },
      addEventListener: (name: string, fn: (event: unknown) => void) => {
        listeners[name] = fn;
      },
    },
    caches: {
      open,
      keys: () => Promise.resolve([...stores.keys()]),
      delete: (name: string) => Promise.resolve(stores.delete(name)),
    },
  });
  const old = await open('career-public-v2');
  await old.put('/running', 'old shell');
  await old.put('/_astro/recorder.abc.js', 'old js');
  await old.put('/offline.html', 'offline');
  let done: Promise<void> | undefined;
  defined(listeners.activate)({
    waitUntil: (promise: Promise<void>) => {
      done = promise;
    },
  });
  await done;
  assert.deepEqual([...stores.keys()], ['career-public-v3']);
  assert.deepEqual(Object.fromEntries(defined(stores.get('career-public-v3'))), {
    '/audio-thoughts': 'old shell',
    '/_astro/recorder.abc.js': 'old js',
  });
});

void test('audio thought titles match the server: first six words, "..." when cut, generated titles replaceable', async () => {
  const { thoughtTitle, isAutoTitle, thoughtExcerpt } = await import('../src/lib/audio-thoughts.ts');
  const cases: Record<string, string> = {
    '': '',
    '  short idea  ': 'short idea',
    'one two three four five six': 'one two three four five six',
    'one two three four five six, seven': 'one two three four five six...',
    '\n\nso I was thinking about\nthe queue design today': 'so I was thinking about the...',
    ['x'.repeat(80)]: `${'x'.repeat(60)}...`,
  };
  for (const [body, want] of Object.entries(cases)) assert.equal(thoughtTitle(body), want);
  for (const title of ['New audio thought', 'Run 2026-09-20 07:15', 'Audio thought 2026-09-23'])
    assert.equal(isAutoTitle(title), true);
  assert.equal(isAutoTitle('Tempo notes'), false);
  assert.equal(thoughtExcerpt({ excerpt: 'from list' }), 'from list');
  assert.equal(thoughtExcerpt({ body: 'full\n\nbody  text' }), 'full body text');
});

void test('recordings list: 12-hour stamps, transcript search, waveform from live levels', async () => {
  const { recordingStamp, matchesThought, thoughtDate, waveformPoints } = await import('../src/lib/audio-thoughts.ts');
  const local = (y: number, m: number, d: number, h: number, min: number) =>
    new Date(y, m - 1, d, h, min).toISOString();
  const now = new Date(2026, 10, 27, 12);
  assert.deepEqual(recordingStamp(local(2026, 11, 1, 10, 11), now), { date: 'NOV 1', time: '10:11 AM' });
  assert.deepEqual(recordingStamp(local(2026, 9, 27, 0, 5), now), { date: 'SEP 27', time: '12:05 AM' });
  assert.deepEqual(recordingStamp(local(2025, 12, 30, 18, 0), now), { date: 'DEC 30 2025', time: '6:00 PM' });
  assert.deepEqual(recordingStamp('not a date', now), { date: '', time: '' });
  assert.equal(thoughtDate(local(2026, 11, 24, 7, 15)), 'Tue 24 Nov · 7:15 AM');
  assert.equal(thoughtDate('nope'), '');

  const thought = { title: 'Graph plan', tags: ['study'], excerpt: 'Breadth first search on grids, then union find.' };
  assert.equal(matchesThought(thought, ''), true);
  assert.equal(matchesThought(thought, '  UNION find '), true, 'transcript text is searched, case-insensitively');
  assert.equal(matchesThought(thought, 'study'), true);
  assert.equal(matchesThought(thought, 'graph'), true);
  assert.equal(matchesThought(thought, 'kafka'), false);
  assert.equal(matchesThought({ title: 'x', tags: [], body: 'full body words' }, 'body'), true);

  const flat = waveformPoints([], { width: 20, height: 44, step: 5 });
  assert.equal(flat, '0,22 5,22 10,22 15,22 20,22');
  // Newest levels sit at the right edge and swing above and below the middle; levels clamp to 0..1.
  assert.equal(waveformPoints([1, 0.5, 2], { width: 20, height: 44, step: 5 }), '0,22 5,22 10,2 15,32 20,2');
  assert.equal(waveformPoints(new Array<number>(100).fill(0), { width: 20, step: 5 }).split(' ').length, 5);
});
