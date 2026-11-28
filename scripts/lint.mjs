#!/usr/bin/env node
// Runs the strict linters, skipping the areas still being cleaned up.
//
//   node scripts/lint.mjs go        golangci-lint (.golangci.yml)
//   node scripts/lint.mjs ts        ESLint (eslint.config.mjs) and tsc with the strictest preset
//   node scripts/lint.mjs all       both
//   add --all to ignore lint/pending/ and lint everything
//
// Each file in lint/pending/ is one area that does not pass yet: its name starts with go- or ts-, and
// each non-comment line is a path glob relative to the repo root. New code is never in a pending area,
// so it is always linted. A cleanup PR fixes its area and deletes the area's file.
import { execFileSync, spawnSync } from 'node:child_process';
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { join, relative } from 'node:path';

const root = join(import.meta.dirname, '..');
const args = process.argv.slice(2);
const target = args.find(a => !a.startsWith('--')) ?? 'all';
const ignorePending = args.includes('--all');

if (!['go', 'ts', 'all'].includes(target)) {
  console.error(`unknown target "${target}": use go, ts or all`);
  process.exit(2);
}

/** Converts a path glob (`*`, `**`, `?`, `[A-L]`) to an anchored regular expression. */
function globToRegExp(glob) {
  let out = '';
  for (let i = 0; i < glob.length; i++) {
    const c = glob[i];
    if (c === '*' && glob[i + 1] === '*') {
      out += '.*';
      i++;
      if (glob[i + 1] === '/') i++;
    } else if (c === '*') out += '[^/]*';
    else if (c === '?') out += '[^/]';
    else if (c === '[') {
      const end = glob.indexOf(']', i);
      out += glob.slice(i, end + 1);
      i = end;
    } else out += c.replace(/[.+^${}()|\\]/g, '\\$&');
  }
  return new RegExp(`^${out}$`);
}

function pendingAreas() {
  const dir = join(root, 'lint', 'pending');
  if (ignorePending || !existsSync(dir)) return [];
  return readdirSync(dir)
    .filter(name => /^(go|ts)-/.test(name))
    .map(name => ({
      name,
      lang: name.slice(0, 2),
      globs: readFileSync(join(dir, name), 'utf8')
        .split('\n')
        .map(l => l.trim())
        .filter(l => l && !l.startsWith('#')),
    }));
}

const areas = pendingAreas();
const pendingGlobs = lang => areas.filter(a => a.lang === lang).flatMap(a => a.globs);
const matchesAny = (path, globs) => globs.some(g => globToRegExp(g).test(path));

function run(cmd, cmdArgs) {
  console.log(`$ ${cmd} ${cmdArgs.join(' ')}`);
  const r = spawnSync(cmd, cmdArgs, { cwd: root, stdio: 'inherit' });
  return r.status === 0;
}

function lintGo() {
  const globs = pendingGlobs('go');
  const dirs = execFileSync('go', ['list', '-f', '{{.Dir}}', './...'], { cwd: root, encoding: 'utf8' })
    .split('\n')
    .filter(Boolean)
    .map(d => relative(root, d) || '.')
    .filter(d => !d.startsWith('node_modules'));
  const kept = dirs.filter(d => !matchesAny(`${d}/`, globs) && !matchesAny(d, globs));
  if (globs.length) console.log(`go: skipping ${dirs.length - kept.length} package(s) in pending areas`);
  if (!kept.length) return true;
  return run('go', [
    'tool',
    '-modfile=tools/go.mod',
    'golangci-lint',
    'run',
    ...kept.map(d => (d === '.' ? '.' : `./${d}`)),
  ]);
}

function lintTs() {
  const globs = pendingGlobs('ts');
  // ESLint and tsc both need the types astro sync writes to .astro/ (astro:content).
  const sync = spawnSync('npx', ['astro', 'sync'], { cwd: root, encoding: 'utf8' });
  if (sync.status !== 0) {
    console.error(`astro sync failed (exit ${sync.status}); ESLint and tsc need the types it writes to .astro/.`);
    console.error(`${sync.stdout ?? ''}${sync.stderr ?? ''}`);
    process.exit(1);
  }
  const eslintOk = run('npx', [
    'eslint',
    '.',
    '--max-warnings',
    '0',
    '--no-error-on-unmatched-pattern',
    ...globs.flatMap(g => ['--ignore-pattern', g]),
  ]);

  console.log('$ npx tsc -p tsconfig.strictest.json --noEmit');
  const tsc = spawnSync('npx', ['tsc', '-p', 'tsconfig.strictest.json', '--noEmit', '--pretty', 'false'], {
    cwd: root,
    encoding: 'utf8',
  });
  const errors = `${tsc.stdout}${tsc.stderr}`
    .split('\n')
    .filter(l => /error TS\d+/.test(l))
    .filter(l => !matchesAny(l.slice(0, l.indexOf('(')), globs));
  for (const e of errors) console.log(e);
  if (globs.length) console.log('tsc: errors in pending areas are not counted');
  return eslintOk && errors.length === 0;
}

const results = [];
if (target === 'go' || target === 'all') results.push(lintGo());
if (target === 'ts' || target === 'all') results.push(lintTs());
if (areas.length) console.log(`pending areas: ${areas.map(a => a.name).join(', ')}`);
process.exit(results.every(Boolean) ? 0 : 1);
