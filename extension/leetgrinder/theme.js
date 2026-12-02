// Architect design system for the extension's pages and in-page UI
// (docs/redesign/design-system.md). The extension cannot load the app's
// /ui/tokens.css, so the four themes' token values are copied here;
// test/theme.test.js fails when they drift from public/ui/tokens.css. Every
// other extension style uses these variables, never raw colors. No browser
// APIs here so `node --test` can exercise it.
(function (root) {
  'use strict';

  const DEFAULT_THEME = 'dark';
  const THEMES = [
    { id: 'dark', label: 'Dark' },
    { id: 'vellum', label: 'Vellum' },
    { id: 'cobalt', label: 'Cobalt' },
    { id: 'concrete', label: 'Concrete' },
  ];
  const TOKENS = {
    dark: {
      scheme: 'dark',
      paper: '#0c0c0b',
      ink: '#eceae3',
      inkRgb: '236, 234, 227',
      accent: '#e0533d',
      inkHover: '#ffffff',
      ink60Alpha: '0.6',
    },
    vellum: {
      scheme: 'light',
      paper: '#f3f1ea',
      ink: '#1a1a17',
      inkRgb: '26, 26, 23',
      accent: '#c2361e',
      inkHover: '#000000',
      ink60Alpha: '0.64',
    },
    cobalt: {
      scheme: 'light',
      paper: '#f7f7f4',
      ink: '#0047ab',
      inkRgb: '0, 71, 171',
      accent: '#d6402a',
      inkHover: '#002f73',
      ink60Alpha: '0.78',
    },
    concrete: {
      scheme: 'dark',
      paper: '#2c2d2f',
      ink: '#efede6',
      inkRgb: '239, 237, 230',
      accent: '#f2c230',
      inkHover: '#ffffff',
      ink60Alpha: '0.6',
    },
  };

  // The app self-hosts these fonts; the extension does not bundle them, so
  // pages without them fall back to the system faces.
  const FONT_SANS = '"Inter Tight", system-ui, -apple-system, "Segoe UI", sans-serif';
  const FONT_MONO = '"IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace';

  // validTheme returns theme when it is one of THEMES, else the default.
  function validTheme(theme) {
    return THEMES.some(t => t.id === theme) ? theme : DEFAULT_THEME;
  }

  // tokenCSS declares the tokens on scope (":root" for extension pages,
  // ":host" for a shadow root), switched by its data-theme attribute.
  function tokenCSS(scope) {
    const rules = THEMES.map(({ id }) => {
      const t = TOKENS[id];
      const attr = `[data-theme="${id}"]`;
      const themed = scope === ':host' ? `:host(${attr})` : `${scope}${attr}`;
      return `${id === DEFAULT_THEME ? `${scope}, ${themed}` : themed} {
  color-scheme: ${t.scheme}; --paper: ${t.paper}; --ink: ${t.ink}; --ink-rgb: ${t.inkRgb};
  --accent: ${t.accent}; --ink-hover: ${t.inkHover}; --ink-60-alpha: ${t.ink60Alpha};
}`;
    });
    rules.push(`${scope} {
  --ink-60: rgba(var(--ink-rgb), var(--ink-60-alpha)); --ink-50: rgba(var(--ink-rgb), 0.5);
  --ink-30: rgba(var(--ink-rgb), 0.3); --ink-14: rgba(var(--ink-rgb), 0.14); --ink-05: rgba(var(--ink-rgb), 0.05);
  --font-sans: ${FONT_SANS}; --font-mono: ${FONT_MONO};
}`);
    return rules.join('\n');
  }

  // ICONS are thin line drawings on a 16 viewBox, stroked in currentColor and
  // never filled, matching src/components/ui/icons.tsx: [tag, attributes].
  const ICONS = {
    clock: [
      ['circle', { cx: '8', cy: '8', r: '6' }],
      ['path', { d: 'M8 4.5 V8 L10.5 9.5' }],
    ],
    pause: [['path', { d: 'M5.5 3 V13 M10.5 3 V13' }]],
    play: [['path', { d: 'M4.5 2.5 L13 8 L4.5 13.5 Z' }]],
    restart: [['path', { d: 'M2.5 8 A5.5 5.5 0 1 0 4.1 4.1 M4.1 1.5 V4.1 H1.5' }]],
  };

  // icon builds an aria-hidden SVG icon in doc; the control around it
  // carries the accessible name.
  function icon(doc, name) {
    const NS = 'http://www.w3.org/2000/svg';
    const svg = doc.createElementNS(NS, 'svg');
    const base = {
      viewBox: '0 0 16 16',
      width: '16',
      height: '16',
      fill: 'none',
      stroke: 'currentColor',
      'stroke-width': '1',
      'stroke-linecap': 'square',
      'aria-hidden': 'true',
      focusable: 'false',
    };
    for (const [key, value] of Object.entries(base)) svg.setAttribute(key, value);
    for (const [tag, attrs] of ICONS[name] || []) {
      const shape = doc.createElementNS(NS, tag);
      for (const [key, value] of Object.entries(attrs)) shape.setAttribute(key, value);
      svg.append(shape);
    }
    return svg;
  }

  const theme = { DEFAULT_THEME, THEMES, TOKENS, validTheme, tokenCSS, ICONS, icon };
  root.LeetgrinderTheme = theme;
  if (typeof module === 'object' && module.exports) module.exports = theme;
})(globalThis);
