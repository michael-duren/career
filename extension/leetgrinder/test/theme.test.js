// The extension's copy of the Architect tokens and its line icons.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import theme from '../theme.js';

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8');

// appTokens parses public/ui/tokens.css into {theme: {name: value}}.
function appTokens() {
  const css = read('../../../public/ui/tokens.css');
  const themes = {};
  for (const [, selectors, body] of css.matchAll(/([^{}]+)\{([^}]*)\}/g)) {
    const id = /\[data-theme="(\w+)"\]/.exec(selectors);
    if (!id || selectors.includes('[data-theme]')) continue;
    themes[id[1]] = Object.fromEntries(
      [...body.matchAll(/(--[\w-]+|color-scheme):\s*([^;]+);/g)].map(m => [m[1], m[2]]),
    );
  }
  return themes;
}

test('the token copy matches public/ui/tokens.css', () => {
  const app = appTokens();
  assert.deepEqual(Object.keys(app), Object.keys(theme.TOKENS));
  assert.deepEqual(
    theme.THEMES.map(t => t.id),
    Object.keys(app),
  );
  for (const [id, t] of Object.entries(theme.TOKENS)) {
    assert.deepEqual(
      {
        'color-scheme': t.scheme,
        '--paper': t.paper,
        '--ink': t.ink,
        '--ink-rgb': t.inkRgb,
        '--accent': t.accent,
        '--ink-hover': t.inkHover,
        '--ink-60-alpha': t.ink60Alpha,
      },
      app[id],
      id,
    );
  }
});

test('tokenCSS switches every theme on the scope and defaults to Dark', () => {
  const host = theme.tokenCSS(':host');
  assert.match(host, /^:host, :host\(\[data-theme="dark"\]\) \{/);
  for (const id of ['vellum', 'cobalt', 'concrete']) {
    assert.ok(host.includes(`:host([data-theme="${id}"]) {`), id);
    assert.ok(host.includes(theme.TOKENS[id].paper), id);
  }
  const page = theme.tokenCSS(':root');
  assert.match(page, /^:root, :root\[data-theme="dark"\] \{/);
  assert.ok(page.includes(':root[data-theme="cobalt"] {'));
  assert.ok(page.includes('--ink-60: rgba(var(--ink-rgb), var(--ink-60-alpha));'));
});

test('validTheme falls back to Dark', () => {
  assert.equal(theme.validTheme('vellum'), 'vellum');
  assert.equal(theme.validTheme('neon'), 'dark');
  assert.equal(theme.validTheme(undefined), 'dark');
});

test('every variable the extension styles use is defined', () => {
  const defined = new Set([...theme.tokenCSS(':root').matchAll(/(--[\w-]+):/g)].map(m => m[1]));
  for (const file of ['../content.js', '../popup.css', '../options.css']) {
    for (const [, name] of read(file).matchAll(/var\(\s*(--[\w-]+)/g)) assert.ok(defined.has(name), `${file}: ${name}`);
  }
});

// fakeDocument records the SVG elements icon() builds.
function fakeDocument() {
  const make = (ns, tag) => ({
    ns,
    tag,
    attrs: {},
    children: [],
    setAttribute(k, v) {
      this.attrs[k] = v;
    },
    append(child) {
      this.children.push(child);
    },
  });
  return { createElementNS: make };
}

test('icons are thin 16-unit line drawings in currentColor, never filled', () => {
  for (const name of ['clock', 'pause', 'play', 'restart']) {
    const svg = theme.icon(fakeDocument(), name);
    assert.equal(svg.tag, 'svg');
    assert.equal(svg.ns, 'http://www.w3.org/2000/svg');
    assert.deepEqual(
      {
        viewBox: svg.attrs.viewBox,
        fill: svg.attrs.fill,
        stroke: svg.attrs.stroke,
        strokeWidth: svg.attrs['stroke-width'],
        hidden: svg.attrs['aria-hidden'],
      },
      { viewBox: '0 0 16 16', fill: 'none', stroke: 'currentColor', strokeWidth: '1', hidden: 'true' },
      name,
    );
    assert.ok(svg.children.length > 0, name);
    for (const shape of svg.children) {
      assert.ok(!('fill' in shape.attrs) && !('stroke' in shape.attrs), name);
    }
  }
});
