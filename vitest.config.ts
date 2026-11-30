// Vitest runs the tests that need JSX or a bundler (src/**/*.test.ts[x], next to the code). The plain
// node:test suites in tests/ stay on `node --test`; `npm test` runs both.
import { defineConfig } from 'vitest/config';

export default defineConfig({
  oxc: { jsx: { runtime: 'automatic', importSource: 'react' } },
  test: {
    include: ['src/**/*.test.{ts,tsx}'],
    environment: 'node',
  },
});
