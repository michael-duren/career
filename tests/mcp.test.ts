import test from 'node:test';
import assert from 'node:assert/strict';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StreamableHTTPClientTransport } from '@modelcontextprotocol/sdk/client/streamableHttp.js';
import { handleCareerMcp } from '../src/lib/mcp-http.ts';
import type { Snapshot } from '../src/lib/workspace.ts';
import { z } from 'zod';
import { defined } from './defined.ts';

const token = 'test-only-private-career-token-1234567890';
const url = 'https://career.example/api/mcp';
const noAudit = () => {
  // These tests do not check audit events.
};
const options = { config: { mode: 'legacy' as const, token, allowedOrigins: [] }, audit: noAudit };
function fixture(): Snapshot {
  return {
    revision: 'r1',
    data: {
      version: 2,
      notes: [
        {
          id: 'database',
          title: 'Database notes',
          topic: 'database',
          description: '',
          tags: [],
          body: 'Raft and storage engines',
        },
      ],
      documents: [],
      books: [],
      companies: [],
      weeks: [],
      personalJournal: [
        {
          id: 'reflection',
          title: 'Reflection',
          date: '2026-09-13',
          description: '',
          tags: [],
          body: 'I enjoy building systems',
        },
      ],
      goals: [
        {
          status: 'planned',
          dependsOn: [],
          id: 'goal-1',
          title: 'Build a database',
          startDate: '2026-09-01',
          endDate: '2026-12-01',
          color: '#67e8f9',
          dailyHours: 1,
          createdAt: '2026-09-01T00:00:00Z',
          updatedAt: '2026-09-01T00:00:00Z',
          steps: [],
          metadata: {},
          notes: [],
        },
      ],
    },
  };
}
const request = (body: unknown, headers = {}, method = 'POST') =>
  new Request(url, {
    method,
    headers: {
      authorization: `Bearer ${token}`,
      'content-type': 'application/json',
      accept: 'application/json, text/event-stream',
      ...headers,
    },
    ...(method === 'POST' ? { body: JSON.stringify(body) } : {}),
  });
const initialize = {
  jsonrpc: '2.0',
  id: 1,
  method: 'initialize',
  params: { protocolVersion: '2025-11-25', capabilities: {}, clientInfo: { name: 'test', version: '1' } },
};

void test('private endpoint fails closed without reading data, independent of browser cookies', async () => {
  let reads = 0;
  const read = () => {
    reads++;
    return Promise.resolve(fixture());
  };
  for (const [headers, status] of [
    [{ authorization: '' }, 401],
    [{ authorization: 'Bearer wrong', cookie: 'auth_token=website-session' }, 401],
    [{ origin: 'https://untrusted.example' }, 403],
    [{ origin: 'null' }, 403],
    [{ 'content-type': 'text/plain' }, 415],
  ] as const) {
    const response = await handleCareerMcp(request(initialize, headers), read, options);
    assert.equal(response.status, status);
    assert.equal(response.headers.get('cache-control'), 'private, no-store');
  }
  assert.equal(
    (await handleCareerMcp(request(initialize), read, { config: { mode: 'disabled' }, audit: noAudit })).status,
    503,
  );
  assert.equal(
    (await handleCareerMcp(request(initialize), read, { config: { mode: 'disabled' }, audit: noAudit })).status,
    503,
  );
  assert.equal((await handleCareerMcp(request(null, {}, 'GET'), read, options)).status, 405);
  assert.equal((await handleCareerMcp(request('x'.repeat(70000)), read, options)).status, 413);
  assert.equal(
    (
      await handleCareerMcp(
        new Request(url, { method: 'POST', headers: request({}).headers, body: '{' }),
        read,
        options,
      )
    ).status,
    400,
  );
  assert.equal(reads, 0);
});

void test('SDK client exercises initialization, read-only discovery, live reads, search, chunking, resources and prompts', async () => {
  let snapshot = fixture();
  const client = new Client({ name: 'test', version: '1' });
  const transport = new StreamableHTTPClientTransport(new URL(url), {
    requestInit: { headers: { authorization: `Bearer ${token}` } },
    fetch: (input, init) => handleCareerMcp(new Request(input, init), () => Promise.resolve(snapshot), options),
  });
  await client.connect(transport);
  try {
    const { tools } = await client.listTools();
    assert.equal(tools.length, 4);
    assert.ok(tools.every(t => t.annotations?.readOnlyHint && t.annotations.destructiveHint === false));
    assert.match(defined(client.getInstructions()), /historical context/);
    // Tool results are JSON in the first text content; schema picks out the fields each assertion reads.
    const call = async <T>(schema: z.ZodType<T>, name: string, args = {}) => {
      const response = await client.callTool({ name, arguments: args });
      const content = defined(z.array(z.object({ type: z.string(), text: z.string() })).parse(response.content)[0]);
      return { response, data: schema.parse(JSON.parse(content.text)) };
    };
    const overviewSchema = z.object({
      goals: z.array(z.object({ startDate: z.string() })),
      counts: z.object({ personal_journal: z.number() }),
    });
    const entriesSchema = z.object({ entries: z.array(z.object({ id: z.string() })), revision: z.string() });
    const chunkSchema = z.object({ text: z.string(), nextOffset: z.number().nullish() });
    const overview = await call(overviewSchema, 'get_career_overview');
    assert.equal(defined(overview.data.goals[0]).startDate, '2026-09-01');
    assert.equal(overview.data.counts.personal_journal, 1);
    snapshot = { ...snapshot, revision: 'r2', data: { ...snapshot.data, goals: [] } };
    assert.deepEqual((await call(overviewSchema, 'get_career_overview')).data.goals, []);
    const list = (await call(entriesSchema, 'list_career_entries', { kind: 'personal_journal', limit: 1 })).data;
    assert.equal(defined(list.entries[0]).id, 'reflection');
    assert.equal(list.revision, 'r2');
    const searchSchema = z.object({ matches: z.array(z.object({ id: z.string() })) });
    const search = (await call(searchSchema, 'search_career_context', { query: 'storage engines' })).data;
    assert.equal(defined(search.matches[0]).id, 'database');
    const first = (await call(chunkSchema, 'read_career_entry', { kind: 'note', id: 'database', length: 10 })).data;
    assert.equal(first.text.length, 10);
    assert.equal(first.nextOffset, 10);
    const rest = (
      await call(chunkSchema, 'read_career_entry', { kind: 'note', id: 'database', offset: 10, revision: 'r2' })
    ).data;
    assert.equal(
      z.object({ body: z.string() }).parse(JSON.parse(first.text + rest.text)).body,
      'Raft and storage engines',
    );
    assert.equal(
      (await call(z.unknown(), 'read_career_entry', { kind: 'note', id: 'database', revision: 'r1' })).response.isError,
      true,
    );
    assert.equal((await call(z.unknown(), 'read_career_entry', { kind: 'goal', id: 'goal-1' })).response.isError, true);
    assert.equal((await client.callTool({ name: 'list_career_entries', arguments: { limit: 500 } })).isError, true);
    const resources = await client.listResources();
    assert.equal(defined(resources.resources[0]).uri, 'career://overview');
    const resource = await client.readResource({ uri: 'career://overview' });
    const content = defined(resource.contents[0]);
    assert.ok('text' in content);
    assert.match(content.text, /r2/);
    assert.equal(defined((await client.listPrompts()).prompts[0]).name, 'career_conversation');
    const prompt = await client.getPrompt({ name: 'career_conversation', arguments: { topic: 'applications' } });
    assert.match(JSON.stringify(prompt), /applications/);
  } finally {
    await client.close();
  }
});

void test('storage failures produce an error instead of an empty career plan or leaked error text', async () => {
  const body = { jsonrpc: '2.0', id: 2, method: 'tools/call', params: { name: 'get_career_overview', arguments: {} } };
  const failingRead = () => Promise.reject(new Error('private storage credential'));
  const response = await handleCareerMcp(request(body), failingRead, options);
  const result: unknown = await response.json();
  assert.equal(z.object({ result: z.object({ isError: z.boolean() }) }).parse(result).result.isError, true);
  assert.doesNotMatch(JSON.stringify(result), /private storage credential/);
  const resource = await handleCareerMcp(
    request({ jsonrpc: '2.0', id: 3, method: 'resources/read', params: { uri: 'career://overview' } }),
    failingRead,
    options,
  );
  const failed: unknown = await resource.json();
  assert.ok(z.object({ error: z.unknown() }).parse(failed).error);
  assert.doesNotMatch(JSON.stringify(failed), /private storage credential/);
});

void test('default audit writes one career_mcp JSON line to stdout without credentials or bodies', async t => {
  const write = process.stdout.write.bind(process.stdout);
  const lines: string[] = [];
  // The test runner reports through stdout too, so only the audit line is captured.
  t.mock.method(
    process.stdout,
    'write',
    (chunk: string | Uint8Array, encoding?: BufferEncoding, callback?: (error?: Error | null) => void) => {
      if (typeof chunk === 'string' && chunk.includes('"career_mcp"')) {
        lines.push(chunk);
        return true;
      }
      return write(chunk, encoding, callback);
    },
  );
  const body = { jsonrpc: '2.0', id: 4, method: 'tools/call', params: { name: 'get_career_overview', arguments: {} } };
  let response: Response;
  try {
    response = await handleCareerMcp(request(body), () => Promise.resolve(fixture()), { config: options.config });
  } finally {
    t.mock.restoreAll();
  }
  assert.equal(response.status, 200);
  assert.equal(lines.length, 1);
  const line = defined(lines[0]);
  assert.ok(line.endsWith('}\n'));
  assert.deepEqual(JSON.parse(line), {
    event: 'career_mcp',
    requestId: response.headers.get('x-request-id'),
    status: 200,
    tool: 'get_career_overview',
  });
  assert.doesNotMatch(line, new RegExp(`${token}|career\\.example|Raft`));
});
