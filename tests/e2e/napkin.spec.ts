import { expect, test, type Locator, type Page } from '@playwright/test';
import { z } from 'zod';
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
    await expect(area.getByRole('button', { name: 'Dictate' })).toBeDisabled();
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

test('preview a scenario with Show answer to its capacity sketch', async ({ page }) => {
  await page.goto('/napkin');
  await page.getByRole('button', { name: 'Start URL shortener' }).click();
  const area = play(page);
  const title = 'Scenario · URL shortener';
  const total = await stepCount(area, title);
  await expect(area.getByRole('region', { name: 'Scenario facts' })).toContainText('New links/day');

  for (let i = 1; i <= total; i++) {
    await expect(area.getByText(`${title} · ${String(i)}/${String(total)}`)).toBeVisible();
    if (i === total) await expect(area.getByRole('region', { name: 'Your capacity sketch' })).toBeVisible();
    await area.getByRole('button', { name: 'Show answer' }).click();
    await expect(area.getByText('skipped · not scored')).toBeVisible();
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
