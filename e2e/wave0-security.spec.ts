import { test, expect } from '@playwright/test';
import {
  buildSafeDirectusUpstreamUrl,
  isAllowedDirectusContentType,
  validateDirectusPath,
} from '../src/lib/directus-proxy';
import { safeHttpUrl } from '../src/lib/safe-url';
import { mockApi } from './mocks';

test.describe('Wave 0 security regressions', () => {
  test('Directus proxy helpers block traversal, dangerous MIME types, and field injection', () => {
    expect(validateDirectusPath(['items', 'theory_lessons'])).toBe('items/theory_lessons');
    expect(validateDirectusPath(['assets', '550e8400-e29b-41d4-a716-446655440000'])).toBe(
      'assets/550e8400-e29b-41d4-a716-446655440000'
    );

    for (const bad of [
      ['files', 'abc'],
      ['items', 'directus_users'],
      ['items', 'theory_lessons', '..'],
      ['items', 'theory_lessons', 'a.b'],
      ['items', 'theory_lessons', 'a%2eb'],
      ['assets', 'not-a-uuid'],
      ['server', 'info'],
    ]) {
      expect(validateDirectusPath(bad)).toBeNull();
    }

    const params = new URLSearchParams({
      fields: '*,user_created.email',
      'deep[author][filter][email][_contains]': '@',
      alias: 'secret',
      aggregate: 'count',
      'filter[slug][_eq]': 'intro',
      'filter[user.email][_eq]': 'x',
      limit: '9999',
    });
    const upstream = buildSafeDirectusUpstreamUrl(
      'http://directus:8055/cms',
      'items/theory_lessons',
      params
    );
    expect(upstream).not.toBeNull();
    expect(upstream?.pathname).toBe('/cms/items/theory_lessons');
    expect(upstream?.searchParams.has('fields')).toBe(false);
    expect(upstream?.searchParams.has('alias')).toBe(false);
    expect(upstream?.searchParams.has('aggregate')).toBe(false);
    expect(upstream?.searchParams.has('deep[author][filter][email][_contains]')).toBe(false);
    expect(upstream?.searchParams.has('filter[user.email][_eq]')).toBe(false);
    expect(upstream?.searchParams.get('filter[slug][_eq]')).toBe('intro');
    expect(upstream?.searchParams.get('limit')).toBe('100');

    expect(isAllowedDirectusContentType('assets/550e8400-e29b-41d4-a716-446655440000', 'image/png')).toBe(true);
    expect(isAllowedDirectusContentType('assets/550e8400-e29b-41d4-a716-446655440000', 'image/svg+xml')).toBe(false);
    expect(isAllowedDirectusContentType('assets/550e8400-e29b-41d4-a716-446655440000', 'text/html')).toBe(false);
    expect(isAllowedDirectusContentType('items/theory_lessons', 'application/json; charset=utf-8')).toBe(true);
    expect(isAllowedDirectusContentType('items/theory_lessons', 'text/html')).toBe(false);
  });

  test('Directus route rejects disallowed paths over HTTP', async ({ request }) => {
    for (const path of [
      '/directus/items/directus_users',
      '/directus/files/123',
      '/directus/assets/not-a-uuid',
      '/directus/users/me',
    ]) {
      const res = await request.get(path);
      expect([400, 403, 404]).toContain(res.status());
    }
  });

  test('safeHttpUrl rejects javascript and data URIs while keeping http/https', () => {
    expect(safeHttpUrl('https://det-academy.ru/path?x=1')).toBe('https://det-academy.ru/path?x=1');
    expect(safeHttpUrl('http://localhost:3000/callback')).toBe('http://localhost:3000/callback');
    expect(safeHttpUrl('javascript:alert(1)')).toBeNull();
    expect(safeHttpUrl('data:text/html,<script>alert(1)</script>')).toBeNull();
    expect(safeHttpUrl('')).toBeNull();
  });

  test('Yandex Metrika does not inject on private routes even when consent is set', async ({ page }) => {
    await page.addInitScript(() => {
      localStorage.setItem('det_cookie_consent', 'true');
      localStorage.setItem('det_auth_token', 'token-user-a');
    });
    await mockApi(page);

    for (const route of ['/auth/verify-email?token=secret-token', '/profile', '/test']) {
      await page.goto(route);
      await expect(page.locator('#yandex-metrika')).toHaveCount(0);
    }
  });
});
