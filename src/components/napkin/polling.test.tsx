// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { NapkinDesignReveal, NapkinReveal, NapkinRound } from '../../lib/napkin/api';
import { GRADING_POLL_MS, HELD_POLL_MS, POLL_ALERT_AFTER } from '../../lib/napkin/play';
import {
  SAMPLE_DESIGN_REVEAL,
  SAMPLE_DESIGN_ROUND,
  SAMPLE_FAILED_DESIGN,
  SAMPLE_PENDING_DESIGN,
} from '../../lib/napkin/samples';
import { NapkinGame } from './NapkinGame';

// The play page while Claude grades a design answer (docs/napkin/spec.md, "Claude grading"): it polls the
// shown step on a timer, slower while a hold keeps grading waiting, stops once the grade lands or fails,
// says so when polls keep failing, and stops for good on a 4xx. Rendered in jsdom with fake timers and a
// stand-in fetch.

Reflect.set(globalThis, 'IS_REACT_ACT_ENVIRONMENT', true);

const STEP = `/api/napkin/rounds/${String(SAMPLE_DESIGN_ROUND.id)}/steps/1`;

const withDesign = (design: NapkinDesignReveal): NapkinReveal => ({ ...SAMPLE_DESIGN_REVEAL, design });

function pendingRound(design: NapkinDesignReveal): NapkinRound {
  const steps = SAMPLE_DESIGN_ROUND.steps.map((step, i) => (i === 1 ? { ...step, reveal: withDesign(design) } : step));
  return { ...SAMPLE_DESIGN_ROUND, steps };
}

interface Reply {
  status: number;
  body: unknown;
}

/** A stand-in fetch: the current round, then each request to the step answered by step(). */
function stubFetch(round: NapkinRound, step: (method: string) => Reply) {
  const calls: { path: string; method: string }[] = [];
  const fetch = vi.fn((input: string, init?: RequestInit) => {
    const path = new URL(input, 'http://localhost').pathname;
    const method = init?.method ?? 'GET';
    calls.push({ path, method });
    let reply: Reply = { status: 404, body: { error: 'not in this test' } };
    if (path === '/api/napkin/rounds/current') reply = { status: 200, body: { round } };
    else if (path === `/api/napkin/rounds/${String(round.id)}`) reply = { status: 200, body: round };
    else if (path === STEP || path === `${STEP}/ticks`) reply = step(method);
    return Promise.resolve(new Response(JSON.stringify(reply.body), { status: reply.status }));
  });
  vi.stubGlobal('fetch', fetch);
  const stepCalls = () => calls.filter(c => c.path === STEP && c.method === 'GET').length;
  return { calls, stepCalls };
}

const question = SAMPLE_DESIGN_ROUND.steps[1]?.question;

let container: HTMLDivElement;
let root: Root;

async function mount() {
  container = document.createElement('div');
  document.body.append(container);
  root = createRoot(container);
  await act(async () => {
    root.render(<NapkinGame />);
    await vi.advanceTimersByTimeAsync(0);
  });
}

const advance = (ms: number) =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });

const alerts = () => [...container.querySelectorAll('[role="alert"]')].map(el => el.textContent);

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  act(() => {
    root.unmount();
  });
  container.remove();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('polling a pending grade', () => {
  it('asks every 2 s while pending and stops when the page unmounts', async () => {
    const { stepCalls } = stubFetch(pendingRound(SAMPLE_PENDING_DESIGN), () => ({
      status: 200,
      body: { question, reveal: withDesign(SAMPLE_PENDING_DESIGN) },
    }));
    await mount();
    expect(container.textContent).toContain('Grading…');
    expect(stepCalls()).toBe(0);
    await advance(GRADING_POLL_MS);
    expect(stepCalls()).toBe(1);
    await advance(GRADING_POLL_MS);
    expect(stepCalls()).toBe(2);
    act(() => {
      root.unmount();
    });
    await advance(GRADING_POLL_MS * 5);
    expect(stepCalls()).toBe(2);
    // afterEach unmounts again: give it a fresh root.
    root = createRoot(container);
  });

  it('asks every 30 s while a hold keeps grading waiting, and shows the pause reason', async () => {
    const held: NapkinDesignReveal = {
      ...SAMPLE_PENDING_DESIGN,
      hold: 'paused',
      holdReason: 'Anthropic API returned 401 authentication_error: check ANTHROPIC_API_KEY',
    };
    const { stepCalls } = stubFetch(pendingRound(held), () => ({
      status: 200,
      body: { question, reveal: withDesign(held) },
    }));
    await mount();
    expect(container.textContent).toContain('check ANTHROPIC_API_KEY');
    await advance(GRADING_POLL_MS * 2);
    expect(stepCalls()).toBe(0);
    await advance(HELD_POLL_MS - GRADING_POLL_MS * 2);
    expect(stepCalls()).toBe(1);
  });

  it('stops once grading failed and shows the error', async () => {
    const { stepCalls } = stubFetch(pendingRound(SAMPLE_PENDING_DESIGN), () => ({
      status: 200,
      body: { question, reveal: withDesign(SAMPLE_FAILED_DESIGN) },
    }));
    await mount();
    await advance(GRADING_POLL_MS);
    expect(stepCalls()).toBe(1);
    expect(container.textContent).toContain('Grading failed');
    expect(container.textContent).toContain(SAMPLE_FAILED_DESIGN.error);
    await advance(GRADING_POLL_MS * 5);
    expect(stepCalls()).toBe(1);
  });
});

describe('failed polls', () => {
  it(`keeps asking through server errors and says so after ${String(POLL_ALERT_AFTER)} in a row`, async () => {
    const { stepCalls } = stubFetch(pendingRound(SAMPLE_PENDING_DESIGN), () => ({
      status: 503,
      body: { error: 'down' },
    }));
    await mount();
    for (let i = 1; i < POLL_ALERT_AFTER; i++) {
      await advance(GRADING_POLL_MS);
      expect(stepCalls()).toBe(i);
      expect(alerts().join(' ')).not.toContain('Could not check on the grade');
    }
    await advance(GRADING_POLL_MS);
    expect(alerts().join(' ')).toContain('Could not check on the grade. Still trying');
    await advance(GRADING_POLL_MS);
    expect(stepCalls()).toBe(POLL_ALERT_AFTER + 1);
  });

  it('clears the alert once a poll gets through again', async () => {
    let failing = true;
    const { stepCalls } = stubFetch(pendingRound(SAMPLE_PENDING_DESIGN), () =>
      failing
        ? { status: 503, body: { error: 'down' } }
        : { status: 200, body: { question, reveal: withDesign(SAMPLE_PENDING_DESIGN) } },
    );
    await mount();
    for (let i = 0; i < POLL_ALERT_AFTER; i++) await advance(GRADING_POLL_MS);
    expect(alerts().join(' ')).toContain('Could not check on the grade');
    failing = false;
    await advance(GRADING_POLL_MS);
    expect(stepCalls()).toBe(POLL_ALERT_AFTER + 1);
    expect(alerts().join(' ')).not.toContain('Could not check on the grade');
  });

  it('keeps asking through a rate limit', async () => {
    const { stepCalls } = stubFetch(pendingRound(SAMPLE_PENDING_DESIGN), () => ({
      status: 429,
      body: { error: 'Too many requests' },
    }));
    await mount();
    await advance(GRADING_POLL_MS);
    await advance(GRADING_POLL_MS);
    expect(stepCalls()).toBe(2);
    expect(alerts().join(' ')).not.toContain('Reload the page');
  });

  it('logs the schema issues of a response it cannot read', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    stubFetch(pendingRound(SAMPLE_PENDING_DESIGN), () => ({ status: 200, body: { question, reveal: { odd: true } } }));
    await mount();
    await advance(GRADING_POLL_MS);
    expect(logged).toHaveBeenCalledWith(expect.stringContaining(STEP.replace('/api/napkin/', '')), expect.any(Array));
  });

  it('stops on a 4xx and says why', async () => {
    const { stepCalls } = stubFetch(pendingRound(SAMPLE_PENDING_DESIGN), () => ({
      status: 404,
      body: { error: 'Round not found' },
    }));
    await mount();
    await advance(GRADING_POLL_MS);
    expect(stepCalls()).toBe(1);
    expect(alerts().join(' ')).toContain('Could not check on the grade (Round not found). Reload the page');
    await advance(HELD_POLL_MS * 2);
    expect(stepCalls()).toBe(1);
  });
});

describe('a tick sent while Claude grades', () => {
  it('polls the step at once when the tick answers 409, with no error', async () => {
    const { calls, stepCalls } = stubFetch(pendingRound(SAMPLE_PENDING_DESIGN), method =>
      method === 'POST'
        ? { status: 409, body: { error: 'These ticks are locked' } }
        : { status: 200, body: { question, reveal: withDesign(SAMPLE_PENDING_DESIGN) } },
    );
    await mount();
    const box = container.querySelector<HTMLInputElement>('section[aria-label="Key points"] input[type="checkbox"]');
    if (!box) throw new Error('no key point to tick');
    await act(async () => {
      box.click();
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(calls.some(c => c.path === `${STEP}/ticks` && c.method === 'POST')).toBe(true);
    // Well before the 2 s poll, the 409 asked for the step again.
    await advance(10);
    expect(stepCalls()).toBe(1);
    expect(alerts().join(' ')).not.toContain('ticks');
  });

  it('resumes polling stopped by a 4xx when the tick answers 409', async () => {
    let lost = true;
    const { stepCalls } = stubFetch(pendingRound(SAMPLE_PENDING_DESIGN), method => {
      if (method === 'POST') return { status: 409, body: { error: 'These ticks are locked' } };
      return lost
        ? { status: 404, body: { error: 'Round not found' } }
        : { status: 200, body: { question, reveal: withDesign(SAMPLE_FAILED_DESIGN) } };
    });
    await mount();
    await advance(GRADING_POLL_MS);
    expect(alerts().join(' ')).toContain('Reload the page');
    lost = false;
    const box = container.querySelector<HTMLInputElement>('section[aria-label="Key points"] input[type="checkbox"]');
    if (!box) throw new Error('no key point to tick');
    await act(async () => {
      box.click();
      await vi.advanceTimersByTimeAsync(0);
    });
    await advance(10);
    expect(stepCalls()).toBe(2);
    expect(alerts().join(' ')).not.toContain('Reload the page');
    expect(container.textContent).toContain('Grading failed');
  });
});
