import { expect, type BrowserContext, type Page } from '@playwright/test';
import { SAMPLE_EMPTY_PROGRESS } from '../../src/lib/napkin/samples.ts';
import { defined } from '../e2e/helpers.ts';

// Shared by the visual suite (tests/visual) and the feature guide's screenshots (tests/screenshots),
// which both run against tests/visual/workspace.json through scripts/visual-tests.sh.

/** Wednesday of the fixture's week (tests/visual/workspace.json); the browser clock is frozen here. */
export const NOW = new Date('2026-11-18T10:30:00-06:00');

/**
 * Makes a page deterministic before it loads: blocks requests that leave the app, answers company
 * logos with 404 (so they show initials), answers Napkin progress as empty, fulfils `routes` with fixed JSON, freezes the clock at NOW
 * and selects the theme.
 */
export async function preparePage(
  page: Page,
  context: BrowserContext,
  baseURL: string | undefined,
  theme: string,
  routes: Record<string, unknown> = {},
) {
  await context.route(
    url => url.origin !== new URL(defined(baseURL, 'baseURL')).origin,
    route => route.abort(),
  );
  // No logos: they come from an outside favicon service; every company shows its initials.
  await context.route('**/api/companies/logo?**', route => route.fulfill({ status: 404, body: '' }));
  // Napkin progress comes from whatever answers the server holds; the shots show none unless a shot
  // routes its own.
  await context.route('**/api/napkin/summary', route => route.fulfill({ json: SAMPLE_EMPTY_PROGRESS }));
  for (const [url, json] of Object.entries(routes)) await context.route(url, route => route.fulfill({ json }));
  await page.clock.setFixedTime(NOW);
  await page.addInitScript(name => {
    localStorage.setItem('career-theme', name);
  }, theme);
}

/** Waits for the page's data, fonts and images. */
export async function settle(page: Page) {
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
