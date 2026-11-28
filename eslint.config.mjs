// Strict ESLint config: typescript-eslint strict + stylistic (type-checked), React hooks,
// strict accessibility, Astro. Run it through `make lint-ts` (or `make check`), which skips the
// areas listed in lint/pending/. Never add eslint-disable comments to get a change through; if a
// rule is wrong for a real case, change this file in its own PR with the reason next to it.
import js from '@eslint/js';
import astro from 'eslint-plugin-astro';
import jsxA11y from 'eslint-plugin-jsx-a11y';
import reactHooks from 'eslint-plugin-react-hooks';
import globals from 'globals';
import tseslint from 'typescript-eslint';

export default tseslint.config(
  {
    ignores: [
      'dist/**',
      '.astro/**',
      'node_modules/**',
      'docs/**',
      'playwright-report*/**',
      'test-results*/**',
      'public/ui/fonts/**',
      '**/*_templ.go',
    ],
  },
  { linterOptions: { reportUnusedDisableDirectives: 'error', noInlineConfig: false } },
  js.configs.recommended,
  ...tseslint.configs.strictTypeChecked,
  ...tseslint.configs.stylisticTypeChecked,
  {
    languageOptions: {
      globals: { ...globals.browser, ...globals.node },
      parserOptions: { projectService: true, tsconfigRootDir: import.meta.dirname },
    },
    rules: {
      '@typescript-eslint/consistent-type-imports': 'error',
      '@typescript-eslint/switch-exhaustiveness-check': 'error',
      eqeqeq: ['error', 'always'],
      'no-console': ['error', { allow: ['warn', 'error'] }],
    },
  },
  {
    files: ['**/*.tsx'],
    plugins: { 'react-hooks': reactHooks, 'jsx-a11y': jsxA11y },
    rules: { ...reactHooks.configs.recommended.rules, ...jsxA11y.flatConfigs.strict.rules },
  },
  ...astro.configs.recommended,
  {
    files: ['extension/**/*.js'],
    languageOptions: {
      globals: { ...globals.webextensions, ...globals.serviceworker, ext: 'readonly' },
    },
  },
  {
    files: ['scripts/**', 'tests/**', '*.config.*', '*.mjs'],
    rules: { 'no-console': 'off' },
  },
  { files: ['**/*.js', '**/*.mjs', '**/*.cjs', '**/*.astro'], ...tseslint.configs.disableTypeChecked },
);
