import { useEffect, useState } from 'react';
import { BookShelf } from './BookShelf';
import { CompanyBoard } from './CompanyBoard';
import MarkdownPreview from './MarkdownPreview';
import { buildShelf, type RawBook } from '../lib/books';
import type { RawCompany } from '../lib/companies';
import type { Document } from '../lib/workspace';
import { readJSON } from '../lib/http';

function expired(response: Response) {
  if (response.status !== 401) return false;
  location.assign(`/login?redirect=${encodeURIComponent(location.pathname + location.search)}`);
  return true;
}

const FAILED = 'Could not load this page.';

/** The API's error message, when the body has a non-empty one. */
function errorText(body: unknown): string | undefined {
  if (typeof body !== 'object' || body === null || !('error' in body)) return undefined;
  return typeof body.error === 'string' && body.error !== '' ? body.error : undefined;
}

function isAbort(error: unknown) {
  return typeof error === 'object' && error !== null && 'name' in error && error.name === 'AbortError';
}

/**
 * The API's { entry, revision } envelope. Only the envelope is checked: the entry is the server's
 * own type, which the views trust as they did before.
 */
function envelope(value: unknown): { entry: object; revision: string } {
  if (typeof value !== 'object' || value === null || !('entry' in value) || !('revision' in value)) {
    throw new Error(FAILED);
  }
  const { entry, revision } = value;
  if (typeof entry !== 'object' || entry === null || typeof revision !== 'string') throw new Error(FAILED);
  return { entry, revision };
}

/** A page of { entry, revision } envelopes and the offset of the next page, or null after the last. */
function page(value: unknown): { entries: object[]; nextOffset: number | null } {
  if (typeof value !== 'object' || value === null || !('entries' in value) || !('nextOffset' in value)) {
    throw new Error(FAILED);
  }
  const { entries, nextOffset } = value;
  if (!Array.isArray(entries) || (nextOffset !== null && typeof nextOffset !== 'number')) throw new Error(FAILED);
  return { entries: entries.map((item: unknown) => envelope(item).entry), nextOffset };
}

function useJSON<T>(url: string, read: (value: unknown) => T) {
  const [data, setData] = useState<T>();
  const [error, setError] = useState('');
  useEffect(() => {
    const controller = new AbortController();
    const load = () => {
      void fetch(url, { cache: 'no-store', signal: controller.signal })
        .then(async response => {
          if (expired(response)) return;
          const value = await readJSON(response, FAILED);
          if (!response.ok) throw new Error(errorText(value) ?? FAILED);
          setData(read(value));
        })
        .catch((value: unknown) => {
          if (!isAbort(value)) setError(value instanceof Error ? value.message : FAILED);
        });
    };
    load();
    window.addEventListener('workspace-saved', load);
    return () => {
      controller.abort();
      window.removeEventListener('workspace-saved', load);
    };
  }, [url, read]);
  return { data, error };
}

function usePagedEntries<T>(url: string, read: (entry: object) => T) {
  const [data, setData] = useState<T[]>();
  const [error, setError] = useState('');
  useEffect(() => {
    const controller = new AbortController();
    let latestRequest = 0;
    const load = () => {
      const request = ++latestRequest;
      void (async () => {
        const entries: T[] = [];
        let offset: number | null = 0;
        while (offset !== null) {
          const response = await fetch(`${url}&offset=${String(offset)}`, {
            cache: 'no-store',
            signal: controller.signal,
          });
          if (expired(response)) return;
          const value = await readJSON(response, FAILED);
          if (!response.ok) throw new Error(errorText(value) ?? FAILED);
          const next = page(value);
          entries.push(...next.entries.map(read));
          offset = next.nextOffset;
        }
        if (request === latestRequest) {
          setData(entries);
          setError('');
        }
      })().catch((value: unknown) => {
        if (request === latestRequest && !isAbort(value)) setError(value instanceof Error ? value.message : FAILED);
      });
    };
    load();
    window.addEventListener('workspace-saved', load);
    return () => {
      controller.abort();
      window.removeEventListener('workspace-saved', load);
    };
  }, [url, read]);
  return { data, error };
}

// Module-level readers, so the hooks' effects do not rerun on every render.
const readBook = (entry: object) => entry as RawBook;
const readCompany = (value: unknown) => {
  const { entry, revision } = envelope(value);
  return { entry: entry as RawCompany, revision };
};
const readDocument = (value: unknown) => {
  const { entry, revision } = envelope(value);
  return { entry: entry as Document, revision };
};

function State({ error }: { error: string }) {
  return (
    <p role={error ? 'alert' : 'status'} className={error ? 'text-accent' : 'text-ink-60'}>
      {error || 'Loading…'}
    </p>
  );
}

export function BooksView() {
  const { data, error } = usePagedEntries('/api/entries/book?limit=100&view=detail', readBook);
  return data ? <BookShelf data={buildShelf(data)} /> : <State error={error} />;
}

export function CompanyView() {
  const slug = decodeURIComponent(location.pathname.slice('/companies/'.length));
  const { data, error } = useJSON(`/api/entries/company?id=${encodeURIComponent(slug)}`, readCompany);
  if (!data) return <State error={error} />;
  return <CompanyBoard initialCompany={data.entry} initialRevision={data.revision} detailSlug={slug} />;
}

export function DocumentView({ id }: { id?: string }) {
  const rawPath = location.pathname.replace(/^\//, '').replace(/\/$/, '');
  const pathID = decodeURIComponent(
    rawPath.startsWith('documents/')
      ? rawPath.slice('documents/'.length)
      : /^2026\/(languages|system-design|os-oss)$/.test(rawPath)
        ? `${rawPath}/index`
        : rawPath,
  );
  const documentID = id ?? pathID;
  const { data, error } = useJSON(`/api/entries/document?id=${encodeURIComponent(documentID)}`, readDocument);
  if (!data) return <State error={error} />;
  const page = data.entry;
  return (
    <>
      {!/^# /m.test(page.body) ? <h1 className="mb-6 mt-0 text-4xl font-extralight">{page.title}</h1> : null}
      <MarkdownPreview body={page.body} />
    </>
  );
}
