import { defineConfig, devices } from '@playwright/test';

// Visual regression suite: screenshots of every page at 1280x800 and 390x844 in all
// four themes, compared against the PNGs in tests/visual/__screenshots__.
//
// Run it with scripts/visual-tests.sh, not directly: the baselines are rendered by
// the Chromium in the official Playwright Docker image against a server seeded from
// tests/visual/workspace.json, and the script recreates exactly that (CI runs the
// same script). Rendering on another OS or font setup would not match.
// `npm run test:e2e` uses playwright.config.ts and never runs these.
const fromEnv = process.env.TEST_BASE_URL;
const baseURL = fromEnv !== undefined && fromEnv !== '' ? fromEnv : 'http://127.0.0.1:18999';
// scripts/visual-tests.sh runs the suite in two phases: every page against the workspace fixture, then
// (VISUAL_PHASE=analysis) the shots that need tests/visual/leetgrinder.sql, which it loads in between.
// Those attempts would change the Leetgrinder dashboard by the server's clock, so the pages never see them.
const ANALYSIS_SPEC = 'leetgrinder-analysis.spec.ts';
const analysisPhase = process.env.VISUAL_PHASE === 'analysis';

export default defineConfig({
  testDir: './tests/visual',
  ...(analysisPhase ? { testMatch: ANALYSIS_SPEC } : { testIgnore: ANALYSIS_SPEC }),
  // One baseline per screenshot name, no per-platform suffix: the suite only ever
  // runs in the Linux Playwright image.
  snapshotPathTemplate: '{testDir}/__screenshots__/{arg}{ext}',
  outputDir: analysisPhase ? './test-results-visual/analysis' : './test-results-visual',
  fullyParallel: true,
  workers: process.env.CI ? 2 : 4,
  retries: 0,
  reporter: process.env.CI
    ? [
        ['list'],
        [
          'html',
          {
            open: 'never',
            outputFolder: analysisPhase ? 'playwright-report-visual/analysis' : 'playwright-report-visual',
          },
        ],
      ]
    : 'list',
  globalSetup: './tests/visual/global-setup.ts',
  expect: {
    // No threshold loosening: the data, clock, fonts and renderer are all pinned, so
    // the pages must match the baselines pixel for pixel.
    toHaveScreenshot: { animations: 'disabled', caret: 'hide', scale: 'css' },
  },
  use: {
    baseURL,
    storageState: 'playwright/.auth/visual-state.json',
    timezoneId: 'America/Chicago',
    locale: 'en-US',
    reducedMotion: 'reduce',
    colorScheme: 'dark',
    // The service worker would answer requests from its cache and around page.route.
    serviceWorkers: 'block',
    trace: 'retain-on-failure',
  },
  projects: [{ name: 'visual', use: { ...devices['Desktop Chrome'], deviceScaleFactor: 1 } }],
});
