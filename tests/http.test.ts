import assert from 'node:assert/strict';
import test from 'node:test';
import { readJSON } from '../src/lib/http.ts';

const html = (status: number) =>
  new Response('<html>Bad Gateway</html>', { status, headers: { 'Content-Type': 'text/html' } });
const aborted = (status: number) =>
  new Response(
    new ReadableStream({
      start(controller) {
        controller.error(new DOMException('The operation was aborted.', 'AbortError'));
      },
    }),
    { status },
  );

void test('readJSON returns the parsed body of a successful or failed JSON response', async () => {
  assert.deepEqual(await readJSON(Response.json({ ok: 1 }), 'bad'), { ok: 1 });
  assert.deepEqual(await readJSON(Response.json({ error: 'nope' }, { status: 409 }), 'bad'), { error: 'nope' });
});

void test('readJSON reads a failed response with a non-JSON body as an empty object', async () => {
  assert.deepEqual(await readJSON(html(502), 'bad'), {});
  assert.deepEqual(await readJSON(new Response('', { status: 500 }), 'bad'), {});
});

void test('readJSON rejects a successful response with a non-JSON or empty body with the given message', async () => {
  for (const response of [html(200), new Response('', { status: 200 })]) {
    await assert.rejects(readJSON(response, 'Could not load.'), (error: unknown) => {
      assert.ok(error instanceof Error);
      assert.ok(!(error instanceof SyntaxError));
      assert.equal(error.message, 'Could not load.');
      return true;
    });
  }
});

void test('readJSON passes other read errors of a successful response through', async () => {
  const lost = new Response(
    new ReadableStream({
      start(controller) {
        controller.error(new TypeError('network error'));
      },
    }),
    { status: 200 },
  );
  await assert.rejects(readJSON(lost, 'Could not load.'), { name: 'TypeError', message: 'network error' });
});

void test('readJSON passes an abort through for successful and failed responses', async () => {
  for (const status of [200, 502]) {
    await assert.rejects(readJSON(aborted(status), 'bad'), { name: 'AbortError' });
  }
});
