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
  {
    // Audio-only takes have their transcript in the adjacent disclosure once transcribed, the WCAG alternative for audio; browsers do not render caption tracks on <audio>.
    files: ['src/components/RunningRecorder.tsx'],
    rules: { 'jsx-a11y/media-has-caption': 'off' },
  },
  {
    // The hidden-textarea copy is the fallback when the Clipboard API refuses (plain-HTTP LAN origin, denied permission, older iOS); it has no non-deprecated replacement.
    files: ['src/components/AgentContextView.tsx'],
    rules: { '@typescript-eslint/no-deprecated': ['error', { allow: [{ from: 'lib', name: 'execCommand' }] }] },
  },
  {
    // The backdrop click on the session and book <dialog>s is a pointer shortcut; keyboard users close them with Escape via onCancel.
    files: ['src/components/WeeklyScheduler.tsx', 'src/components/BookShelf.tsx'],
    rules: {
      'jsx-a11y/click-events-have-key-events': 'off',
      'jsx-a11y/no-noninteractive-element-interactions': 'off',
    },
  },
  {
    // Drafts are restored from localStorage after hydration (client:load) and a failed draft write is reported from the effect; state cannot start from localStorage without a hydration mismatch.
    files: ['src/components/WorkspaceEditor.tsx'],
    rules: { 'react-hooks/set-state-in-effect': 'off' },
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
