import { expect, test } from '@playwright/test';
import { mockApi } from './mocks';

test.describe('QA P0/P1/P2 fixes', () => {
  test('/vocabulary cards link to /vocabulary/[word] and normalize capitalization', async ({ page }) => {
    await mockApi(page);
    await page.route('**/api/v1/vocabulary**', async (route) => {
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          total: 2,
          entries: [
            {
              id: 'vocab-1',
              word: 'abate',
              ipa: '/əˈbeɪt/',
              pos: 'verb',
              level: 'C1',
              meaningRu: 'ослабевать',
              definitionEn: 'to become less strong',
              example: 'The storm began to abate.',
              collocations: ['abate gradually'],
              source: 'awl',
            },
            {
              id: 'vocab-2',
              word: 'affect',
              ipa: '/əˈfekt/',
              pos: 'verb',
              level: 'B1',
              meaningRu: 'влиять',
              definitionEn: 'to have an effect on',
              example: 'Climate can affect crops.',
              collocations: ['affect directly'],
              source: 'awl',
            },
          ],
        }),
      });
    });

    await page.goto('/vocabulary');
    await expect(page.getByRole('link', { name: 'Abate', exact: true })).toHaveAttribute('href', '/vocabulary/abate');
    await expect(page.getByRole('link', { name: 'Affect', exact: true })).toHaveAttribute('href', '/vocabulary/affect');
    await expect(page.getByRole('button', { name: /\(\.\.\.\)/ })).toHaveCount(0);
  });

  test('/institutions KPI cards do not overflow on 390px mobile and CTA link has no nested button', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.addInitScript(() => {
      localStorage.setItem('det_locale', 'en');
    });
    await mockApi(page);
    await page.goto('/institutions');
    const unconfirmed = page.getByText('Unconfirmed', { exact: true });
    await expect(unconfirmed).toBeVisible();
    const overflows = await page.evaluate(() => {
      const card = Array.from(document.querySelectorAll('div')).find((el) =>
        el.textContent?.includes('Unconfirmed') && el.className.includes('rounded-2xl')
      );
      if (!card) return true;
      return card.scrollWidth > card.clientWidth + 1;
    });
    expect(overflows).toBe(false);

    const nestedButton = await page.locator('a button').count();
    expect(nestedButton).toBe(0);
  });

  test('/profile and /teacher show consistent auth guard with Sign In CTA', async ({ page }) => {
    await page.addInitScript(() => {
      localStorage.setItem('det_locale', 'en');
    });
    await mockApi(page);

    await page.goto('/profile');
    await expect(page.getByRole('button', { name: /Sign In or Register/i })).toBeVisible();

    await page.goto('/teacher');
    await expect(page.getByText(/Teacher & School Sign-In/i)).toBeVisible();
    await expect(page.getByRole('button', { name: /Sign In or Register/i })).toBeVisible();
  });

  test('EN mode localizes AuthModal register hint/Yandex, Live Drill buttons, and document title', async ({ page }) => {
    await page.addInitScript(() => {
      localStorage.setItem('det_locale', 'en');
      localStorage.setItem('det_cookie_consent', 'true');
    });
    await mockApi(page);

    await page.goto('/practice');
    await expect(page).toHaveTitle(/Interactive Practice Hub/);
    expect(await page.locator('a button').count()).toBe(0);

    await page.getByRole('button', { name: /Sign In/i }).first().click();
    const dialog = page.getByRole('dialog');
    await expect(dialog.getByRole('button', { name: 'Yandex' })).toBeVisible();
    await dialog.getByRole('button', { name: /Register/i }).click();
    await expect(dialog.getByText(/At least 8 characters, including one letter and one digit/i)).toBeVisible();
    await page.keyboard.press('Escape');

    await page.goto('/theory/read-and-select');
    await expect(page.getByRole('button', { name: 'Fake (No)' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Real (Yes)' })).toBeVisible();
    await expect(page.getByText(/Course source:/i)).toHaveCount(0);
  });
});
