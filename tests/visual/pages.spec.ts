import { readFileSync } from 'node:fs';
import { test, expect, type Page } from '@playwright/test';
import { z } from 'zod';
import { napkinSchemas } from '../../src/lib/napkin/api.ts';
import { THEMES } from '../../src/lib/theme.ts';
import { defined } from '../e2e/helpers.ts';
import {
  SAMPLE_DESIGN_ROUND,
  SAMPLE_GRADED_ROUND,
  SAMPLE_HISTORY,
  SAMPLE_REPLAY_ROUND,
  SAMPLE_VISUAL_ROUND,
} from '../../src/lib/napkin/samples.ts';

// Every page at desktop and phone size in every theme, against tests/visual/workspace.json.
// Run with scripts/visual-tests.sh (see playwright.visual.config.ts and docs/developer.md).
//
// Determinism: the browser clock is frozen at NOW (the fixture's dates are relative to
// it), the time zone is the scheduler's, outside requests are blocked, company logos
// answer 404 (initials), and each page waits for its data, fonts and images before the
// shot. The server keeps its real clock (Leetgrinder's day, the scheduler's capacity and
// missed sessions). That is stable because the fixture's schedule week ends 2026-11-22,
// before the baselines were made, and it has no Leetgrinder attempts (the server dates
// those itself). Keep it that way: add nothing the server dates by today, or mask it
// with toHaveScreenshot's `mask`. Goal dates may be in the future; the browser renders
// them against NOW.
//
// "phone" is a 390px Desktop Chrome viewport (no touch emulation), like ui-check.

// Wednesday of the fixture's week (tests/visual/workspace.json).
const NOW = new Date('2026-11-18T10:30:00-06:00');

const VIEWPORTS = [
  { name: 'desktop', size: { width: 1280, height: 800 } },
  { name: 'phone', size: { width: 390, height: 844 } },
] as const;

interface Shot {
  name: string;
  path: string;
  signedOut?: boolean;
  /** Fixed API answers for a page whose content is otherwise random. */
  routes?: Record<string, unknown>;
}

// Napkin history the server cannot hold without dating it by today: Home's last round and the history list.
const napkinHistory = { '**/api/napkin/history?*': SAMPLE_HISTORY };

// Napkin rounds captured from the API (tests/visual/napkin-rounds.json): one open on a reveal for each visual
// type the samples above do not show, and a played URL-shortener scenario on its summary.
const NAPKIN_ROUNDS = z
  .object({
    chars: napkinSchemas.round,
    pipe: napkinSchemas.round,
    stack: napkinSchemas.round,
    fan: napkinSchemas.round,
    meter: napkinSchemas.round,
    nodes: napkinSchemas.round,
    duel: napkinSchemas.round,
    summary: napkinSchemas.round,
  })
  .parse(JSON.parse(readFileSync(new URL('napkin-rounds.json', import.meta.url), 'utf8')));

/** A /napkin shot that resumes a fixed round instead of starting a random one. */
const napkinShot = (name: string, round: unknown): Shot => ({
  name,
  path: '/napkin',
  routes: { '**/api/napkin/rounds/current': { round } },
});

const PAGES: Shot[] = [
  { name: 'home', path: '/', routes: napkinHistory },
  { name: 'timeline', path: '/timeline' },
  { name: 'schedule', path: '/weekly-scheduler' },
  { name: 'leetgrinder', path: '/leetgrinder' },
  { name: 'companies', path: '/companies' },
  { name: 'people', path: '/connections' },
  { name: 'books', path: '/books' },
  { name: 'journal', path: '/journal' },
  { name: 'notes', path: '/notes' },
  { name: 'audio-thoughts', path: '/audio-thoughts' },
  { name: 'agents', path: '/agents' },
  // A Napkin round comes from a random seed, so the page resumes a fixed sample round instead.
  { name: 'napkin', path: '/napkin', routes: { '**/api/napkin/rounds/current': { round: SAMPLE_VISUAL_ROUND } } },
  // A scenario's design step, answered, with a few key points and a red flag ticked.
  {
    name: 'napkin-design',
    path: '/napkin',
    routes: { '**/api/napkin/rounds/current': { round: SAMPLE_DESIGN_ROUND } },
  },
  // The same design step graded by Claude: marks with evidence quotes, your ticks, red flags and notes.
  {
    name: 'napkin-graded',
    path: '/napkin',
    routes: { '**/api/napkin/rounds/current': { round: SAMPLE_GRADED_ROUND } },
  },
  // A reveal for each visual type: character boxes, unit chain, time stack, fan-out lanes, log scale with a
  // load meter, node grid and constraint bars. The capacity sketch is on the summary and the design step.
  ...(['chars', 'pipe', 'stack', 'fan', 'meter', 'nodes', 'duel'] as const).map(type =>
    napkinShot(`napkin-reveal-${type}`, NAPKIN_ROUNDS[type]),
  ),
  // A played scenario's summary: score, XP, self-check stat, the capacity sketch and every step's row.
  napkinShot('napkin-summary', NAPKIN_ROUNDS.summary),
  { name: 'napkin-numbers', path: '/napkin/numbers' },
  { name: 'napkin-history', path: '/napkin/history', routes: napkinHistory },
  {
    name: 'napkin-replay',
    path: `/napkin/history?round=${String(SAMPLE_REPLAY_ROUND.id)}`,
    routes: { [`**/api/napkin/rounds/${String(SAMPLE_REPLAY_ROUND.id)}`]: SAMPLE_REPLAY_ROUND },
  },
  { name: 'settings-modules', path: '/settings/modules' },
  { name: 'login', path: '/login', signedOut: true },
];

// Grows the viewport to the page's full height instead of taking a full-page shot, so
// fixed parts (the phone tab bar) sit at the bottom of the page as when scrolled there,
// not over the content where the first screen ended.
async function growToContent(page: Page, size: { width: number; height: number }) {
  let height = size.height;
  for (let i = 0; i < 3; i++) {
    const content = await page.evaluate(() => document.documentElement.scrollHeight);
    if (content <= height) return;
    expect(content, 'page taller than 6000px: shots would crop it').toBeLessThanOrEqual(6000);
    height = content;
    await page.setViewportSize({ width: size.width, height });
  }
  expect(
    await page.evaluate(() => document.documentElement.scrollHeight),
    'page height did not settle',
  ).toBeLessThanOrEqual(height);
}

async function settle(page: Page) {
  await page.waitForLoadState('networkidle');
  await expect(page.locator('body')).not.toContainText(/Loading[\w ]*…/);
  await page.evaluate(async () => {
    await document.fonts.ready;
    // Lazy images below the first screen would never start loading.
    for (const img of document.images) img.loading = 'eager';
    await Promise.all(
      [...document.images]
        .filter(img => !img.complete)
        .map(
          img =>
            new Promise(done => {
              img.onload = img.onerror = done;
            }),
        ),
    );
  });
}

for (const theme of THEMES) {
  for (const viewport of VIEWPORTS) {
    test.describe(`${theme} ${viewport.name}`, () => {
      test.use({ viewport: viewport.size });

      for (const shot of PAGES) {
        test(shot.name, async ({ page, baseURL, context }) => {
          if (shot.signedOut) await context.clearCookies();
          await context.route(
            url => url.origin !== new URL(defined(baseURL, 'baseURL')).origin,
            route => route.abort(),
          );
          // No logos: they come from an outside favicon service; every company shows its initials.
          await context.route('**/api/companies/logo?**', route => route.fulfill({ status: 404, body: '' }));
          for (const [url, json] of Object.entries(shot.routes ?? {}))
            await context.route(url, route => route.fulfill({ json }));
          await page.clock.setFixedTime(NOW);
          await page.addInitScript(name => {
            localStorage.setItem('career-theme', name);
          }, theme);

          await page.goto(shot.path);
          await settle(page);
          await growToContent(page, viewport.size);
          await settle(page);
          await expect(page).toHaveScreenshot(`${shot.name}-${viewport.name}-${theme}.png`);
        });
      }
    });
  }
}
