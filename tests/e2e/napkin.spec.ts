import { expect, test, type Locator, type Page } from '@playwright/test';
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

test('play a tier 1 drill to its summary with the keyboard', async ({ page }) => {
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
    const field = area.getByRole('textbox', { name: 'Your answer' });
    if (await field.isVisible()) {
      await field.fill(answerFor(await field.getAttribute('placeholder')));
      await expect(area.getByText(/^= /)).toBeVisible();
      await field.press('Enter');
    } else {
      await area.getByRole('group', { name: 'Options' }).waitFor();
      await page.keyboard.press('1');
      await expect(area.getByRole('button', { pressed: true })).toHaveCount(1);
      await page.keyboard.press('Enter');
    }
    await expect(area.getByText('/100')).toBeVisible();
    await expect(area.getByRole('button', { name: i === total ? 'Finish' : 'Next' })).toBeFocused();
    if (i === total)
      await expect(area.getByRole('region', { name: 'Answer' }).getByText('open book ×0.75')).toBeVisible();
    await page.keyboard.press('Enter');
  }

  await expect(area.getByText(`${title} · done`)).toBeVisible();
  await expect(area.getByRole('row')).toHaveCount(total + 1);
  await expect(area.getByRole('button', { name: 'Another drill' })).toBeVisible();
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
