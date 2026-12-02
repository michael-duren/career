const isAbort = (error: unknown) => error instanceof DOMException && error.name === 'AbortError';

/**
 * readJSON reads a response body as JSON. A failed response whose body cannot be read as JSON (a
 * proxy's HTML error page, say, or a connection lost mid-body) reads as {}, so the caller falls back
 * to its own message. A successful response must be JSON: a body that is not rejects with
 * `malformed`, and other read errors reject as they are. Aborts always reject as aborts.
 */
export async function readJSON(response: Response, malformed: string): Promise<unknown> {
  try {
    return (await response.json()) as unknown;
  } catch (error) {
    if (isAbort(error)) throw error;
    if (!response.ok) return {};
    if (error instanceof SyntaxError) throw new Error(malformed, { cause: error });
    throw error;
  }
}
