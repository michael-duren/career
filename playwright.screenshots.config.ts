import { defineConfig, devices } from '@playwright/test';

// The feature guide's screenshots (docs/features.md, docs/images/features/): each page in the Dark theme at
// 1280x800, against tests/visual/workspace.json. Regenerate them with scripts/feature-screenshots.sh, which
// runs this config through scripts/visual-tests.sh (same seeded server, clock and Playwright image as the
// visual suite). They are documentation, not tests: nothing is compared.
const fromEnv = process.env.TEST_BASE_URL;
const baseURL = fromEnv !== undefined && fromEnv !== '' ? fromEnv : 'http://127.0.0.1:18999';

export default defineConfig({
  testDir: './tests/screenshots',
  outputDir: './test-results-screenshots',
  fullyParallel: true,
  workers: 4,
  retries: 0,
  reporter: 'list',
  globalSetup: './tests/visual/global-setup.ts',
  use: {
    baseURL,
    storageState: 'playwright/.auth/visual-state.json',
    timezoneId: 'America/Chicago',
    locale: 'en-US',
    reducedMotion: 'reduce',
    colorScheme: 'dark',
    serviceWorkers: 'block',
    viewport: { width: 1280, height: 800 },
  },
  projects: [
    {
      name: 'screenshots',
      use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1 },
    },
  ],
});
