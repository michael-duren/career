import { expect, test, type Locator, type Page } from '@playwright/test';
import { z } from 'zod';
import {
  SAMPLE_DESIGN_REVEAL,
  SAMPLE_DESIGN_ROUND,
  SAMPLE_GRADED_REVEAL,
  SAMPLE_HISTORY,
  SAMPLE_PENDING_DESIGN,
} from '../../src/lib/napkin/samples.ts';
import { defined } from './helpers.ts';

// The /napkin play page (docs/napkin/spec.md, "Core loop" and "Pages") against the real API: every round
// is generated from a random seed, so the tests answer whatever comes up rather than fixed values.

const play = (page: Page) => page.getByRole('region', { name: 'Play' });

/** Reads the step count from the "Title · 1/8" line. */
async function stepCount(area: Locator, title: string): Promise<number> {
  const line = area.getByText(new RegExp(`^${title} · 1/\\d+$`));
  await expect(line).toBeVisible();
  const total = /\/(\d+)$/.exec(defined(await line.textContent(), 'the step line'))?.[1];
  return Number(defined(total, 'the step count'));
}

/** A typed answer the field accepts for its unit, read from its placeholder. */
function answerFor(placeholder: string | null): string {
  if (placeholder === 'e.g. 400 GB') return '400 GB';
  if (placeholder === 'e.g. 7') return '7';
  if (placeholder === 'e.g. 1.4 Gbps') return '1.4 Gbps';
  if (placeholder === 'e.g. 25 ms') return '25 ms';
  return '1.2k';
}

test('play a tier 1 drill to its summary', async ({ page }) => {
  await page.goto('/napkin');
  await page.getByRole('button', { name: 'Drill tier 1 Units' }).click();
  const area = play(page);
  const title = 'Drill · Tier 1 Units';
  const total = await stepCount(area, title);

  for (let i = 1; i <= total; i++) {
    await expect(area.getByText(`${title} · ${String(i)}/${String(total)}`)).toBeVisible();
    if (i === total) {
      // Peeking at the numbers sheet while the question is open marks it open book.
      await page.locator('summary', { hasText: 'Numbers to know' }).click();
      await expect(page.getByText('Seconds per day')).toBeVisible();
      await expect(area.getByText('Open book ×0.75')).toBeVisible();
    }
    // Tier 1 asks only for typed answers.
    const field = area.getByRole('textbox', { name: 'Your answer' });
    await field.fill(answerFor(await field.getAttribute('placeholder')));
    await expect(area.getByText(/^= /)).toBeVisible();
    await area.getByRole('button', { name: 'Check' }).click();
    await expect(area.getByText('/100')).toBeVisible();
    // No reveal is text only: tier 1 draws a log scale or character boxes, both labelled images.
    await expect(area.getByRole('region', { name: 'Answer' }).getByRole('img').first()).toBeVisible();
    if (i === total)
      await expect(area.getByRole('region', { name: 'Answer' }).getByText('open book ×0.75')).toBeVisible();
    await area.getByRole('button', { name: i === total ? 'Finish' : 'Next' }).click();
  }

  await expect(area.getByText(`${title} · done`)).toBeVisible();
  await expect(area.getByRole('row')).toHaveCount(total + 1);
  await expect(area.getByRole('button', { name: 'Another drill' })).toBeVisible();
});

test('play a scenario to its summary with the keyboard only', async ({ page }) => {
  await page.goto('/napkin');
  await page.getByRole('button', { name: 'Start URL shortener' }).focus();
  await page.keyboard.press('Enter');
  const area = play(page);
  const title = 'Scenario · URL shortener';
  const total = await stepCount(area, title);
  let choices = 0;

  for (let i = 1; i <= total; i++) {
    await expect(area.getByText(`${title} · ${String(i)}/${String(total)}`)).toBeVisible();
    // The number field; the design step's text area shares its name.
    const field = area.getByRole('textbox', { name: 'Your answer' }).and(area.locator('input'));
    const options = area.getByRole('group', { name: 'Options' });
    const show = area.getByRole('button', { name: 'Show answer' });
    if (await field.isVisible()) {
      await expect(field).toBeFocused();
      await page.keyboard.type(answerFor(await field.getAttribute('placeholder')));
      await page.keyboard.press('Enter');
    } else if (await options.isVisible()) {
      choices++;
      const first = options.getByRole('button').first();
      await expect(first).toBeFocused();
      // Option keys only act inside the step: from the rail they leave the options alone.
      await page.getByRole('button', { name: 'Mixed drill · weakest first' }).focus();
      await page.keyboard.press('b');
      await expect(options.getByRole('button', { pressed: true })).toHaveCount(0);
      await first.focus();
      await page.keyboard.press('b');
      await expect(options.getByRole('button', { pressed: true })).toHaveCount(1);
      await page.keyboard.press('Enter');
    } else {
      // The design step: the text area has focus, Ctrl+Enter is Done, Space ticks the first key point,
      // and saving the self-check moves focus to Finish.
      const essay = area.getByRole('textbox', { name: 'Your answer' });
      await expect(essay).toBeFocused();
      await expect(show).toBeVisible();
      await page.keyboard.type('Reads dominate at 100:1: cache by region, one primary takes the writes.');
      await page.keyboard.press('Control+Enter');
      const first = area.getByRole('region', { name: 'Key points' }).getByRole('checkbox').first();
      await expect(first).toBeFocused();
      await page.keyboard.press('Space');
      await expect(first).toBeChecked();
      await area.getByRole('button', { name: 'Save self-check' }).focus();
      await page.keyboard.press('Enter');
      await expect(area.getByText('Self-check saved', { exact: true })).toBeVisible();
    }
    await expect(area.getByRole('region', { name: 'Answer' })).toBeVisible();
    await expect(area.getByRole('button', { name: i === total ? 'Finish' : 'Next' })).toBeFocused();
    await page.keyboard.press('Enter');
  }

  expect(choices).toBeGreaterThan(0);
  await expect(area.getByRole('heading', { name: `${title} · done` })).toBeFocused();
  await expect(area.getByRole('cell', { name: 'skip' })).toHaveCount(0);
  await expect(area.getByText('Design · self-check')).toBeVisible();
});

const SCENARIOS = ['URL shortener', 'Chat app', 'Ride-share locations', 'Contest leaderboard'];

/** The header stats and ladder the summary API reports. */
async function progress(page: Page) {
  return z
    .object({ xp: z.number(), answered: z.number(), accuracy: z.number().nullable(), ladder: z.array(z.unknown()) })
    .parse(await (await page.request.get('/api/napkin/summary')).json());
}

/** Starts the scenario, skips every step before its design step through the API, and reloads onto it. */
async function openDesignStep(page: Page, baseURL: string | undefined, name: string): Promise<Locator> {
  await page.goto('/napkin');
  await page.getByRole('button', { name: `Start ${name}` }).click();
  const area = play(page);
  const total = await stepCount(area, `Scenario · ${name}`);
  const current = z
    .object({ round: z.object({ id: z.number() }) })
    .parse(await (await page.request.get('/api/napkin/rounds/current')).json());
  for (let n = 0; n < total - 1; n++) {
    const skipped = await page.request.post(`/api/napkin/rounds/${String(current.round.id)}/steps/${String(n)}`, {
      headers: { origin: defined(baseURL, 'baseURL') },
      data: { skip: true },
    });
    expect(skipped.ok()).toBe(true);
  }
  await page.reload();
  await expect(area.getByText(`Scenario · ${name} · ${String(total)}/${String(total)}`)).toBeVisible();
  await expect(area.getByRole('region', { name: 'Your capacity sketch' })).toBeVisible();
  return area;
}

for (const name of SCENARIOS) {
  test(`write and self-check the ${name} design step`, async ({ page, baseURL }) => {
    const area = await openDesignStep(page, baseURL, name);
    const before = await progress(page);
    const essay = area.getByRole('textbox', { name: 'Your answer' });
    // The e2e server has no transcription set up.
    await expect(area.getByRole('button', { name: 'Dictate' })).toBeDisabled();
    await expect(area.getByRole('button', { name: 'Dictate' })).toHaveAttribute(
      'title',
      'Dictation needs transcription set up',
    );
    await expect(area.getByText('0 / 3000')).toBeVisible();

    // Done with nothing written stays put.
    await area.getByRole('button', { name: 'Done' }).click();
    await expect(area.getByRole('alert')).toHaveText('Write something first, or use Show answer');
    await expect(area.getByRole('region', { name: 'Answer' })).toHaveCount(0);

    await area.getByRole('button', { name: 'Start 3:00 timer' }).click();
    await expect(area.getByRole('timer')).toHaveText(/^[23]:\d\d$/);
    const answer = 'Reads dominate, so I scale the read path with caches; writes fit one primary.';
    await essay.fill(answer);
    await expect(area.getByText(`${String(answer.length)} / 3000`)).toBeVisible();
    // What you've typed survives opening the numbers sheet, which costs nothing here.
    await page.locator('summary', { hasText: 'Numbers to know' }).click();
    await expect(page.getByText('Seconds per day')).toBeVisible();
    await expect(essay).toHaveValue(answer);
    await expect(area.getByText('Open book ×0.75')).toHaveCount(0);

    await area.getByRole('button', { name: 'Done' }).click();
    const feedback = area.getByRole('region', { name: 'Answer' });
    await expect(feedback.getByText('Tick what you covered')).toBeVisible();
    // The test server has no ANTHROPIC_API_KEY, so the step says why it is a self-check.
    await expect(feedback.getByText('AI grading needs an API key · check yourself')).toBeVisible();
    await expect(essay).toHaveAttribute('readonly', '');
    await expect(essay).toHaveValue(answer);
    await expect(area.getByRole('timer')).toHaveCount(0);
    await expect(feedback.getByText('self-graded · not counted toward XP or unlocks')).toBeVisible();
    await expect(feedback.getByText('Model answer', { exact: true })).toBeVisible();
    await expect(feedback.getByText('Interviewer follows up')).toBeVisible();
    await expect(feedback.getByText('0/100')).toBeVisible();

    // The score follows the ticks: the first key point's weight, less 10 for a red flag.
    const points = feedback.getByRole('region', { name: 'Key points' });
    const first = points.getByRole('listitem').first();
    const weight = Number(defined(await first.locator('span.font-mono').last().textContent(), 'a weight'));
    await first.getByRole('checkbox').check();
    await expect(feedback.getByText(`${String(weight)}/100`)).toBeVisible();
    await feedback.getByRole('region', { name: 'Red flags' }).getByRole('checkbox').first().check();
    const score = Math.max(0, weight - 10);
    await expect(feedback.getByText(`${String(score)}/100`)).toBeVisible();

    await feedback.getByRole('button', { name: 'Save self-check' }).click();
    await expect(feedback.getByText('Self-check saved', { exact: true })).toBeVisible();
    await expect(feedback.getByRole('button', { name: 'Save self-check' })).toHaveCount(0);
    for (const box of await feedback.getByRole('checkbox').all()) await expect(box).toBeDisabled();
    await expect(feedback.getByRole('button', { name: 'Finish' })).toBeFocused();

    await feedback.getByRole('button', { name: 'Finish' }).click();
    await expect(area.getByText(`Scenario · ${name} · done`)).toBeVisible();
    await expect(area.getByText('Design · self-check')).toBeVisible();
    await expect(area.getByText('Previewed. Play it for real when ready.')).toBeVisible();
    const row = area.getByRole('row').last();
    await expect(row).toContainText('Design question');
    await expect(row).toContainText('self-check');
    await expect(row.getByRole('cell').nth(2)).toHaveText(String(score));
    await expect(row.getByRole('cell').nth(3)).toHaveText('+0');
    // The self-check leaves XP, answers and accuracy as they were.
    expect(await progress(page)).toEqual(before);
  });

  test(`show the answer to the ${name} design step`, async ({ page, baseURL }) => {
    const area = await openDesignStep(page, baseURL, name);
    await area.getByRole('button', { name: 'Show answer' }).click();
    const feedback = area.getByRole('region', { name: 'Answer' });
    await expect(feedback.getByText('skipped · not scored')).toBeVisible();
    await expect(feedback.getByText('Key points and a model answer')).toBeVisible();
    await expect(area.getByRole('textbox', { name: 'Your answer' })).toHaveCount(0);
    await expect(feedback.getByText('/100')).toHaveCount(0);
    await expect(feedback.getByRole('button', { name: 'Save self-check' })).toHaveCount(0);
    expect(await feedback.getByRole('checkbox').count()).toBeGreaterThan(0);
    for (const box of await feedback.getByRole('checkbox').all()) await expect(box).toBeDisabled();
    await expect(feedback.getByText('Model answer', { exact: true })).toBeVisible();
    await expect(feedback.getByText('Interviewer follows up')).toBeVisible();

    await feedback.getByRole('button', { name: 'Finish' }).click();
    await expect(area.getByText(`Scenario · ${name} · done`)).toBeVisible();
    await expect(area.getByText('Design · self-check')).toHaveCount(0);
    await expect(area.getByRole('row').last()).not.toContainText('self-check');
    await expect(area.getByRole('row').last().getByRole('cell').nth(2)).toHaveText('skip');
  });
}

test('a step answered in another tab reloads the round without an error', async ({ page, baseURL }) => {
  await page.goto('/napkin');
  await page.getByRole('button', { name: 'Start Chat app' }).click();
  const area = play(page);
  await stepCount(area, 'Scenario · Chat app');
  const current = z
    .object({ round: z.object({ id: z.number() }) })
    .parse(await (await page.request.get('/api/napkin/rounds/current')).json());
  const answered = await page.request.post(`/api/napkin/rounds/${String(current.round.id)}/steps/0`, {
    headers: { origin: defined(baseURL, 'baseURL') },
    data: { skip: true },
  });
  expect(answered.ok()).toBe(true);

  await area.getByRole('button', { name: 'Show answer' }).click();
  await expect(area.getByText(/^Scenario · Chat app · 2\/\d+$/)).toBeVisible();
  await expect(area.getByRole('alert')).toHaveCount(0);
  await expect(area.locator('[aria-invalid]')).toHaveCount(0);
  await expect(area.locator(':focus')).toHaveCount(1);
});

test('preview a scenario with Show answer to its capacity sketch and design step', async ({ page }) => {
  await page.goto('/napkin');
  await page.getByRole('button', { name: 'Start URL shortener' }).click();
  const area = play(page);
  const title = 'Scenario · URL shortener';
  const total = await stepCount(area, title);
  await expect(area.getByRole('region', { name: 'Scenario facts' })).toContainText('New links/day');

  for (let i = 1; i <= total; i++) {
    await expect(area.getByText(`${title} · ${String(i)}/${String(total)}`)).toBeVisible();
    if (i === total) {
      // The last step is the design question, with the sketch of the answers so far above its prompt.
      await expect(area.getByText('Written · design')).toBeVisible();
      await expect(area.getByRole('region', { name: 'Your capacity sketch' })).toBeVisible();
      await expect(area.getByRole('textbox', { name: 'Your answer' })).toBeVisible();
    }
    await area.getByRole('button', { name: 'Show answer' }).click();
    await expect(area.getByText('skipped · not scored')).toBeVisible();
    if (i === total) {
      const feedback = area.getByRole('region', { name: 'Answer' });
      await expect(feedback.getByRole('region', { name: 'Key points' })).toBeVisible();
      await expect(feedback.getByText('Model answer', { exact: true })).toBeVisible();
      await expect(feedback.getByText('Interviewer follows up')).toBeVisible();
    }
    await area.getByRole('button', { name: i === total ? 'Finish' : 'Next' }).click();
  }

  await expect(area.getByText(`${title} · done`)).toBeVisible();
  await expect(area.getByText('Previewed. Play it for real when ready.')).toBeVisible();
  const sketch = area.getByRole('list', { name: 'Capacity sketch' });
  await expect(sketch).toContainText('Clients');
  await expect(sketch.getByRole('listitem')).not.toHaveCount(1);
  await expect(area.getByRole('cell', { name: 'skip' })).toHaveCount(total);
  await expect(area.getByRole('button', { name: 'Same scenario, new numbers' })).toBeVisible();
});

test('resume the unfinished round after a reload', async ({ page }) => {
  await page.goto('/napkin');
  await page.getByRole('button', { name: 'Start Chat app' }).click();
  const area = play(page);
  await stepCount(area, 'Scenario · Chat app');
  await area.getByRole('button', { name: 'Show answer' }).click();
  await area.getByRole('button', { name: 'Next' }).click();
  await expect(area.getByText(/^Scenario · Chat app · 2\/\d+$/)).toBeVisible();
  await page.reload();
  await expect(area.getByText(/^Scenario · Chat app · 2\/\d+$/)).toBeVisible();
});

/** Answers the open typed step and returns the openBook flag the page sent with it. */
async function answerAndReadOpenBook(page: Page, area: Locator): Promise<unknown> {
  const field = area.getByRole('textbox', { name: 'Your answer' });
  await field.fill(answerFor(await field.getAttribute('placeholder')));
  const sent = page.waitForRequest(
    request => request.method() === 'POST' && /\/api\/napkin\/rounds\/\d+\/steps\/\d+$/.test(request.url()),
  );
  await area.getByRole('button', { name: 'Check' }).click();
  const body = z.object({ openBook: z.unknown() }).parse((await sent).postDataJSON());
  await expect(area.getByText('/100')).toBeVisible();
  return body.openBook;
}

test('the numbers page shows the whole sheet and marks nothing open book', async ({ page }) => {
  await page.goto('/napkin');
  await page.getByRole('button', { name: 'Drill tier 1 Units' }).click();
  const area = play(page);
  const title = 'Drill · Tier 1 Units';
  await stepCount(area, title);

  // Peeking at the rail's sheet marks the open question open book: the answer says so.
  await page.locator('summary', { hasText: 'Numbers to know' }).click();
  expect(await answerAndReadOpenBook(page, area)).toBe(true);
  await area.getByRole('button', { name: 'Next' }).click();
  await expect(area.getByText(new RegExp(`^${title} · 2/\\d+$`))).toBeVisible();

  // The full page, opened from the rail while step 2 is open, carries no penalty back to the play page.
  await page.getByRole('link', { name: 'Full page, no penalty →' }).click();
  await expect(page).toHaveURL(/\/napkin\/numbers$/);
  await expect(page.getByRole('heading', { level: 1, name: 'Numbers' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Numbers' })).toHaveAttribute('aria-current', 'page');
  await expect(page.getByText('Seconds per day')).toBeVisible();
  await expect(page.getByRole('heading', { level: 2 })).not.toHaveCount(0);

  await page.getByRole('navigation', { name: 'Napkin math pages' }).getByRole('link', { name: 'Play' }).click();
  await expect(area.getByText(new RegExp(`^${title} · 2/\\d+$`))).toBeVisible();
  await expect(area.getByText('Open book ×0.75')).toHaveCount(0);
  expect(await answerAndReadOpenBook(page, area)).toBe(false);
  await expect(area.getByRole('region', { name: 'Answer' }).getByText('open book ×0.75')).toHaveCount(0);
});

test('history lists a finished round and replays its reveals', async ({ page }) => {
  await page.goto('/napkin');
  await page.getByRole('button', { name: 'Drill tier 1 Units' }).click();
  const area = play(page);
  const title = 'Drill · Tier 1 Units';
  const total = await stepCount(area, title);
  // Peeking at the sheet on the first step makes the round open book.
  await page.locator('summary', { hasText: 'Numbers to know' }).click();
  for (let i = 1; i <= total; i++) {
    await expect(area.getByText(`${title} · ${String(i)}/${String(total)}`)).toBeVisible();
    const field = area.getByRole('textbox', { name: 'Your answer' });
    await field.fill(answerFor(await field.getAttribute('placeholder')));
    await area.getByRole('button', { name: 'Check' }).click();
    await expect(area.getByText('/100')).toBeVisible();
    await area.getByRole('button', { name: i === total ? 'Finish' : 'Next' }).click();
  }
  await expect(area.getByText(`${title} · done`)).toBeVisible();
  const earned = defined(
    await area
      .getByText(/^\+\d+$/)
      .first()
      .textContent(),
    'the XP earned',
  );

  await page.goto('/napkin/history');
  const newest = page.getByRole('table', { name: 'Finished rounds, newest first' }).getByRole('row').nth(1);
  await expect(newest).toContainText(title);
  await expect(newest).toContainText(earned);
  await expect(newest).toContainText('open book');

  await newest.getByRole('link', { name: new RegExp(`^${title}\\s*, replay the round from `) }).click();
  await expect(page).toHaveURL(/\/napkin\/history\?round=\d+$/);
  const replay = page.getByRole('region', { name: 'Replay' });
  await expect(replay.getByText(`${title} · done`)).toBeVisible();
  await expect(replay.getByRole('region', { name: /^Step \d+$/ })).toHaveCount(total);
  await expect(replay.getByRole('region', { name: 'Answer' })).toHaveCount(total);
  await expect(
    replay.getByRole('region', { name: 'Step 1' }).getByText('open book ×0.75', { exact: true }),
  ).toBeVisible();
  await expect(replay.getByRole('button', { name: /^(Next|Finish|Check|Show answer)$/ })).toHaveCount(0);
  await page.getByRole('link', { name: '← All rounds' }).click();
  await expect(page).toHaveURL(/\/napkin\/history$/);
});

test('replaying a scenario shows its design step', async ({ page }) => {
  await page.goto('/napkin');
  await page.getByRole('button', { name: 'Start Contest leaderboard' }).click();
  const area = play(page);
  const title = 'Scenario · Contest leaderboard';
  const total = await stepCount(area, title);
  for (let i = 1; i <= total; i++) {
    await expect(area.getByText(`${title} · ${String(i)}/${String(total)}`)).toBeVisible();
    await area.getByRole('button', { name: 'Show answer' }).click();
    await area.getByRole('button', { name: i === total ? 'Finish' : 'Next' }).click();
  }
  await expect(area.getByText(`${title} · done`)).toBeVisible();

  await page.goto('/napkin/history');
  const newest = page.getByRole('table', { name: 'Finished rounds, newest first' }).getByRole('row').nth(1);
  await expect(newest).toContainText(title);
  await expect(newest).toContainText('preview');
  await newest.getByRole('link').click();
  const design = page.getByRole('region', { name: `Step ${String(total)}` });
  await expect(design.getByRole('region', { name: 'Your capacity sketch' })).toBeVisible();
  await expect(design.getByRole('region', { name: 'Design answer' })).toContainText('shown · not scored');
  await expect(design.getByText('Model answer', { exact: true })).toBeVisible();
});

test('Napkin math off: its pages 404 and Home hides its section', async ({ page, request, baseURL }) => {
  const origin = defined(baseURL, 'baseURL');
  const settings = z
    .object({ modules: z.record(z.string(), z.boolean()) })
    .parse(await (await request.get('/api/settings')).json());
  const patch = async (modules: Record<string, boolean>) => {
    const response = await request.patch('/api/settings', { headers: { origin }, data: { modules } });
    expect(response.status(), await response.text()).toBe(200);
  };
  const home = async () => {
    await page.goto('/');
    await expect(page.getByText('Loading today…')).toHaveCount(0);
    await expect(page.getByText('Loading your last round…')).toHaveCount(0);
  };
  try {
    await patch({ ...settings.modules, napkin: true });
    await home();
    await expect(page.getByRole('heading', { name: 'NAPKIN MATH' })).toBeVisible();

    await patch({ ...settings.modules, napkin: false });
    for (const path of ['/napkin', '/napkin/numbers', '/napkin/history', '/api/napkin/history'])
      expect((await request.get(path, { maxRedirects: 0 })).status(), path).toBe(404);
    await home();
    await expect(page.getByRole('heading', { name: 'NAPKIN MATH' })).toHaveCount(0);
  } finally {
    await patch(settings.modules);
  }
});

test('history Load more appends the next page once, and says when it fails', async ({ page }) => {
  const [newest, middle, oldest] = SAMPLE_HISTORY.rounds;
  const offsets: string[] = [];
  let failNext = true;
  await page.route('**/api/napkin/history?*', async route => {
    const offset = new URL(route.request().url()).searchParams.get('offset') ?? '0';
    offsets.push(offset);
    if (offset === '0') return route.fulfill({ json: { rounds: [newest, middle], nextOffset: 2 } });
    if (failNext) {
      failNext = false;
      return route.fulfill({ status: 503, json: { error: 'History is unavailable; please retry.' } });
    }
    // A round finished meanwhile shifts the pages: the second page repeats the last row of the first.
    return route.fulfill({ json: { rounds: [middle, oldest], nextOffset: null } });
  });
  await page.goto('/napkin/history');
  const table = page.getByRole('table', { name: 'Finished rounds, newest first' });
  await expect(table.getByRole('row')).toHaveCount(3);
  const more = page.getByRole('button', { name: 'Load more' });

  await more.click();
  await expect(page.getByRole('alert')).toHaveText('History is unavailable; please retry.');
  await expect(table.getByRole('row')).toHaveCount(3);
  await expect(more).toBeEnabled();

  await more.click();
  await expect(table.getByRole('row')).toHaveCount(4);
  await expect(page.getByRole('alert')).toHaveCount(0);
  await expect(more).toHaveCount(0);
  for (const round of [newest, middle, oldest])
    await expect(
      table.getByRole('link', {
        name: new RegExp(`^${defined(round, 'a sample round').title}\\s*, replay the round from `),
      }),
    ).toHaveCount(1);
  expect(offsets).toEqual(['0', '2', '2']);
});

test('a self-check saved in another tab shows the saved result with a notice', async ({ page, baseURL }) => {
  const area = await openDesignStep(page, baseURL, 'Chat app');
  // Read the round while it is still the unfinished one: Done finishes it.
  const current = z
    .object({ round: z.object({ id: z.number(), stepCount: z.number() }) })
    .parse(await (await page.request.get('/api/napkin/rounds/current')).json());
  await area.getByRole('textbox', { name: 'Your answer' }).fill('Partition messages by conversation id.');
  await area.getByRole('button', { name: 'Done' }).click();
  const feedback = area.getByRole('region', { name: 'Answer' });
  await expect(feedback.getByText('Tick what you covered')).toBeVisible();
  const saved = await page.request.post(
    `/api/napkin/rounds/${String(current.round.id)}/steps/${String(current.round.stepCount - 1)}/ticks`,
    { headers: { origin: defined(baseURL, 'baseURL') }, data: { points: [], flags: [], save: true } },
  );
  expect(saved.ok()).toBe(true);

  await feedback.getByRole('button', { name: 'Save self-check' }).click();
  await expect(area.getByRole('status')).toHaveText('Already saved elsewhere. Showing the saved result.');
  await expect(area.getByRole('alert')).toHaveCount(0);
  await expect(area.getByText(`Scenario · Chat app · done`)).toBeVisible();
  await expect(area.getByText('Design · self-check')).toBeVisible();
});

test('the settings panel says AI grading needs a key', async ({ page }) => {
  await page.goto('/napkin');
  const settings = page.getByRole('region', { name: 'Napkin settings' });
  await settings.locator('summary').click();
  const toggle = settings.getByRole('switch', { name: 'AI grading of design answers' });
  await expect(toggle).toBeDisabled();
  await expect(toggle).toHaveAttribute('aria-checked', 'false');
  await expect(settings.getByText('Needs ANTHROPIC_API_KEY on the server.')).toBeVisible();
  await expect(settings.getByText(/^\d+ \/ \d+ requests$/)).toBeVisible();
});

test('a pending grade polls until the grade lands', async ({ page }) => {
  // The test server has no key, so the API is stood in for: the step is pending twice, then graded.
  const round = {
    ...SAMPLE_DESIGN_ROUND,
    steps: [
      SAMPLE_DESIGN_ROUND.steps[0],
      {
        question: SAMPLE_DESIGN_ROUND.steps[1]?.question,
        reveal: { ...SAMPLE_DESIGN_REVEAL, design: SAMPLE_PENDING_DESIGN },
      },
    ],
  };
  const graded = {
    ...round,
    steps: [round.steps[0], { question: round.steps[1]?.question, reveal: SAMPLE_GRADED_REVEAL }],
  };
  let polls = 0;
  await page.route('**/api/napkin/rounds/current', route => route.fulfill({ json: { round } }));
  await page.route(`**/api/napkin/rounds/${String(round.id)}/steps/1`, route => {
    polls++;
    const reveal = polls < 3 ? round.steps[1]?.reveal : SAMPLE_GRADED_REVEAL;
    return route.fulfill({ json: { question: round.steps[1]?.question, reveal } });
  });
  await page.route(`**/api/napkin/rounds/${String(round.id)}`, route => route.fulfill({ json: graded }));
  // The page's timers run on a paused clock, so each 2 s poll is one runFor.
  await page.clock.install({ time: new Date('2026-11-18T10:30:00') });
  await page.clock.pauseAt(new Date('2026-11-18T10:30:01'));
  await page.goto('/napkin');
  const area = play(page);
  const feedback = area.getByRole('region', { name: 'Answer' });
  await expect(feedback.getByText('Grading…')).toBeVisible();
  await expect(feedback.getByText('Model answer', { exact: true })).toHaveCount(0);
  for (let poll = 1; poll <= 3; poll++) {
    await page.clock.runFor(2000);
    await expect.poll(() => polls).toBe(poll);
  }
  await expect(feedback.getByText('Graded by Claude', { exact: true })).toBeVisible();
  await expect(feedback.getByText('35/100')).toBeVisible();
  await expect(feedback.getByText('You ticked 3 · Claude found 3')).toBeVisible();
  await expect(feedback.getByText('Model answer', { exact: true })).toBeVisible();
  // Once graded, polling stops.
  await page.clock.runFor(10_000);
  expect(polls).toBe(3);
});
