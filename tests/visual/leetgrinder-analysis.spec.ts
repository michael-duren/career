import { test, expect } from '@playwright/test';
import { THEMES } from '../../src/lib/theme.ts';
import { growToContent, preparePage, settle } from './page-helpers.ts';

// Attempts with finished analyses (tests/visual/leetgrinder.sql), in every theme at desktop and phone size.
// scripts/visual-tests.sh runs this after pages.spec.ts (VISUAL_PHASE=analysis in playwright.visual.config.ts).
//
// Each shot is the attempt alone: the rest of the problem page (recall, next due, the flag's age) is dated by
// the server's clock, which the browser's frozen clock does not reach.

const VIEWPORTS = [
  { name: 'desktop', size: { width: 1280, height: 800 } },
  { name: 'phone', size: { width: 390, height: 844 } },
] as const;

const SHOTS = [
  // The analysis judged the stated time wrong: "Revise your complexity", opened.
  { name: 'leetgrinder-revise', slug: 'two-sum', open: true },
  // The same verdict already answered: the revised values and the note on what is still flagged.
  { name: 'leetgrinder-revised', slug: 'valid-anagram', open: false },
] as const;

for (const theme of THEMES) {
  for (const viewport of VIEWPORTS) {
    test.describe(`${theme} ${viewport.name}`, () => {
      test.use({ viewport: viewport.size });

      for (const shot of SHOTS) {
        test(shot.name, async ({ page, baseURL, context }) => {
          await preparePage(page, context, baseURL, theme);
          await page.goto(`/leetgrinder/problem/${shot.slug}`);
          await settle(page);
          const attempt = page.locator('article.attempt');
          await expect(attempt).toHaveCount(1);
          const revise = attempt.locator('details.analysis-revise');
          if (shot.open) {
            await revise.locator('summary').click();
            await expect(revise).toHaveAttribute('open', '');
            const form = revise.locator('form.attempt-form');
            await expect(form.locator('select[name="timeComplexity"]')).toHaveValue('O(n²)');
            await expect(form.locator('select[name="spaceComplexity"]')).toHaveValue('O(1)');
          } else {
            await expect(attempt).toContainText('Revised after the assessment');
            await expect(attempt).toContainText('The solution is still judged not optimal');
          }
          // Keeps the phone's fixed tab bar below the attempt instead of over it.
          await growToContent(page, viewport.size);
          await settle(page);
          console.log('BOX', theme, viewport.name, shot.name, JSON.stringify(await attempt.boundingBox()), JSON.stringify(await page.evaluate(() => {
            const main = document.querySelector('h1')?.parentElement;
            return { scroll: window.scrollY, vh: window.innerHeight, kids: main ? [...main.children].slice(0, 8).map(e => e.tagName + '.' + e.className + ':' + e.getBoundingClientRect().top + '/' + e.getBoundingClientRect().height) : [], fonts: [...document.fonts].map(f => f.family + ':' + f.status).join(','), text: document.querySelector('.review-state')?.textContent };
          })));
          await expect(attempt).toHaveScreenshot(`${shot.name}-${viewport.name}-${theme}.png`);
        });
      }
    });
  }
}
