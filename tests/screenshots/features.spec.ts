import { readFileSync } from 'node:fs';
import { expect, test, type Locator, type Page } from '@playwright/test';
import { z } from 'zod';
import { napkinSchemas } from '../../src/lib/napkin/api.ts';
import {
  SAMPLE_DESIGN_ROUND,
  SAMPLE_GRADED_ROUND,
  SAMPLE_HISTORY,
  SAMPLE_VISUAL_ROUND,
} from '../../src/lib/napkin/samples.ts';
import { preparePage, settle } from '../visual/page-helpers.ts';

// The feature guide's screenshots: docs/images/features/<name>.png, the first screen of each page in the Dark
// theme at 1280x800. Run with scripts/feature-screenshots.sh (see playwright.screenshots.config.ts).

interface Shot {
  name: string;
  path: string;
  signedOut?: boolean;
  /** Fixed API answers for a page whose content is otherwise random or dated by the server. */
  routes?: Record<string, unknown>;
  /** What to do on the page before the shot, such as opening a panel. */
  act?: (page: Page) => Promise<void>;
}

const napkinHistory = { '**/api/napkin/history?*': SAMPLE_HISTORY };
const summaryRound = z
  .object({ summary: napkinSchemas.round })
  .parse(JSON.parse(readFileSync(new URL('../visual/napkin-rounds.json', import.meta.url), 'utf8'))).summary;
const napkinRound = (round: unknown) => ({ '**/api/napkin/rounds/current': { round } });

/** Scrolls so the element sits near the top of the screen, for a part of the page below the first screen. */
const scrollTo = (locator: (page: Page) => Locator) => async (page: Page) => {
  await locator(page).evaluate(el => {
    el.scrollIntoView({ block: 'start' });
    window.scrollBy(0, -72);
  });
};

const SHOTS: Shot[] = [
  { name: 'login', path: '/login', signedOut: true },
  { name: 'home', path: '/', routes: napkinHistory },
  {
    name: 'search',
    path: '/',
    routes: napkinHistory,
    act: async page => {
      await page.getByPlaceholder('Search everything').fill('graph');
      await expect(page.locator('#search-panel')).not.toContainText(/Searching/i);
    },
  },
  { name: 'timeline', path: '/timeline' },
  { name: 'agents', path: '/agents' },
  { name: 'schedule', path: '/weekly-scheduler' },
  { name: 'leetgrinder', path: '/leetgrinder' },
  { name: 'leetgrinder-attempt', path: '/leetgrinder/log?problem=number-of-islands' },
  { name: 'leetgrinder-todos', path: '/leetgrinder/todos' },
  { name: 'napkin-drill', path: '/napkin', routes: napkinRound(SAMPLE_VISUAL_ROUND) },
  {
    name: 'napkin-design',
    path: '/napkin',
    routes: napkinRound(SAMPLE_DESIGN_ROUND),
    act: scrollTo(page => page.getByText('Tick what you covered', { exact: true })),
  },
  {
    name: 'napkin-graded',
    path: '/napkin',
    routes: napkinRound(SAMPLE_GRADED_ROUND),
    act: scrollTo(page => page.getByText('Graded by Claude', { exact: true })),
  },
  { name: 'napkin-summary', path: '/napkin', routes: napkinRound(summaryRound) },
  { name: 'napkin-numbers', path: '/napkin/numbers' },
  { name: 'napkin-history', path: '/napkin/history', routes: napkinHistory },
  { name: 'companies', path: '/companies' },
  {
    name: 'people',
    path: '/connections',
    act: async page => {
      await page.getByText('Ava Thompson').first().click();
    },
  },
  { name: 'people-queue', path: '/connections?tab=queue' },
  { name: 'people-employers', path: '/connections?tab=employers' },
  { name: 'books', path: '/books' },
  { name: 'journal', path: '/journal' },
  { name: 'notes', path: '/notes' },
  { name: 'audio-thoughts', path: '/audio-thoughts' },
  { name: 'setup', path: '/setup' },
  { name: 'settings-modules', path: '/settings/modules' },
  { name: 'settings-theme', path: '/settings/theme' },
];

for (const shot of SHOTS) {
  test(shot.name, async ({ page, baseURL, context }) => {
    if (shot.signedOut) await context.clearCookies();
    await preparePage(page, context, baseURL, 'dark', shot.routes);
    await page.goto(shot.path);
    await settle(page);
    if (shot.act) {
      await shot.act(page);
      await settle(page);
    }
    await page.screenshot({ path: `docs/images/features/${shot.name}.png`, animations: 'disabled', caret: 'hide' });
  });
}
