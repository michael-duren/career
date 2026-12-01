import { expect, test, type Page, type Route } from '@playwright/test';
import {
  SAMPLE_ANSWER,
  SAMPLE_DESIGN_QUESTION,
  SAMPLE_DESIGN_ROUND,
  SAMPLE_QUESTION,
} from '../../src/lib/napkin/samples.ts';

// Dictate on the design step (docs/napkin/spec.md, "Dictation") with Chromium's fake microphone. The e2e server
// has no transcription set up, so the dictation API is answered here; internal/server/napkin_dictation_test.go
// covers the server against a fake whisper. launchOptions starts its own browser, so this lives apart from
// napkin.spec.ts, as audio-recorder.spec.ts does.
test.use({
  permissions: ['microphone'],
  launchOptions: { args: ['--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream'] },
});

const TRANSCRIPT = 'Reads dominate at 100:1, so cache by region.';

/** Serves an unanswered design step as the current round and turns dictation on. */
async function openDesignStep(page: Page) {
  const round = {
    ...SAMPLE_DESIGN_ROUND,
    finishedAt: null,
    summary: null,
    steps: [
      { question: SAMPLE_QUESTION, reveal: SAMPLE_ANSWER.reveal },
      { question: SAMPLE_DESIGN_QUESTION, reveal: null },
    ],
  };
  await page.route('**/api/napkin/rounds/current', route => route.fulfill({ json: { round } }));
  await page.route('**/api/napkin/dictation', route =>
    route.request().method() === 'GET' ? route.fulfill({ json: { enabled: true } }) : route.fallback(),
  );
  await page.goto('/napkin');
  const area = page.getByRole('region', { name: 'Play' });
  await expect(area.getByRole('region', { name: 'Your capacity sketch' })).toBeVisible();
  return area;
}

/** Holds dictation POSTs until release() so the test can see "Transcribing…". */
async function holdDictation(page: Page, respond: (route: Route) => Promise<void>) {
  const bodies: { contentType: string; body: string }[] = [];
  const { promise: released, resolve: release } = Promise.withResolvers<undefined>();
  await page.route('**/api/napkin/dictation', async route => {
    if (route.request().method() !== 'POST') return route.fallback();
    bodies.push({
      contentType: (await route.request().headerValue('content-type')) ?? '',
      body: route.request().postDataBuffer()?.toString('latin1') ?? '',
    });
    await released;
    return respond(route);
  });
  return { bodies, release };
}

test('dictate a clip: Stop · time while recording, then the transcript lands at the cursor', async ({ page }) => {
  const area = await openDesignStep(page);
  const { bodies, release } = await holdDictation(page, route => route.fulfill({ json: { text: TRANSCRIPT } }));
  const essay = area.getByRole('textbox', { name: 'Your answer' });
  await essay.fill('Writes fit one primary.');
  // Put the cursor at the start: the transcript goes there, not at the end.
  await essay.press('Home');

  const dictate = area.getByRole('button', { name: 'Dictate' });
  await expect(dictate).toBeEnabled();
  await expect(dictate).not.toHaveClass(/border-dashed/);
  await dictate.click();
  const stop = area.getByRole('button', { name: /^Stop · 0:0\d$/ });
  await expect(stop).toBeVisible();
  await expect(stop.locator('.bg-accent.motion-safe\\:animate-pulse')).toHaveCount(1);
  await expect(area.getByRole('button', { name: 'Stop · 0:01' })).toBeVisible();
  // The answer can't be sent while a take is under way.
  const done = area.getByRole('button', { name: 'Done' });
  const show = area.getByRole('button', { name: 'Show answer' });
  await expect(done).toBeDisabled();
  await expect(show).toBeDisabled();
  await stop.click();

  const transcribing = area.getByRole('button', { name: 'Transcribing…' });
  await expect(transcribing).toBeDisabled();
  await expect(done).toBeDisabled();
  await expect(show).toBeDisabled();
  await expect.poll(() => bodies.length).toBe(1);
  release(undefined);
  await expect(essay).toHaveValue(`${TRANSCRIPT} Writes fit one primary.`);
  await expect(essay).toBeFocused();
  // The cursor sits after the transcript and the space that keeps it off the next word.
  expect(await essay.evaluate(el => (el instanceof HTMLTextAreaElement ? el.selectionStart : -1))).toBe(
    TRANSCRIPT.length + 1,
  );
  await expect(area.getByRole('button', { name: 'Dictate' })).toBeEnabled();
  await expect(done).toBeEnabled();
  await expect(show).toBeEnabled();
  await expect(area.getByText(`${String(TRANSCRIPT.length + 24)} / 3000`)).toBeVisible();

  // One multipart clip, the recorder's own audio type.
  const [sent] = bodies;
  expect(sent?.contentType).toMatch(/^multipart\/form-data; boundary=/);
  expect(sent?.body).toMatch(/name="audio"; filename="dictation"\r\nContent-Type: audio\/webm/);
});

test('a failed transcription says so and leaves the answer as it was', async ({ page }) => {
  const area = await openDesignStep(page);
  const { release } = await holdDictation(page, route =>
    route.fulfill({
      status: 503,
      json: { error: 'The transcriber is not answering. Try again, or type your answer.' },
    }),
  );
  release(undefined);
  const essay = area.getByRole('textbox', { name: 'Your answer' });
  await essay.fill('Cache by region.');
  await area.getByRole('button', { name: 'Dictate' }).click();
  await expect(area.getByRole('button', { name: 'Stop · 0:01' })).toBeVisible();
  await area.getByRole('button', { name: /^Stop · / }).click();
  await expect(area.getByRole('alert')).toHaveText('The transcriber is not answering. Try again, or type your answer.');
  await expect(essay).toHaveValue('Cache by region.');
  await expect(area.getByRole('button', { name: 'Dictate' })).toBeEnabled();
});
