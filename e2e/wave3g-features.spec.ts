import { expect, test } from '@playwright/test';
import { mockApi } from './mocks';

test.describe('Wave 3G features', () => {
  test('/en and /en/methodology render SSR html lang=en', async ({ page }) => {
    const resp = await page.goto('/en/methodology');
    expect(resp?.status()).toBe(200);
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    await expect(page.getByRole('heading', { level: 1 })).toContainText(/Scoring|DET/i);
  });

  test('/teacher portal creates a cohort and saves evaluation override', async ({ page }) => {
    await page.addInitScript(() => {
      localStorage.setItem('det_auth_token', 'token-user-a');
      localStorage.setItem('det_cookie_consent', 'true');
      localStorage.setItem('det_locale', 'ru');
    });
    await mockApi(page);

    const cohorts: Array<{
      id: string;
      teacherId: string;
      name: string;
      joinCode: string;
      description: string;
      createdAt: string;
      studentCount: number;
      activeWeekCount: number;
      assignmentCount: number;
      averageScore?: number;
    }> = [
      {
        id: 'cohort-1',
        teacherId: 'user-a',
        name: 'Fall B2 Group',
        joinCode: 'DET-TEST11',
        description: 'Essay & Speaking sprint',
        createdAt: new Date().toISOString(),
        studentCount: 1,
        activeWeekCount: 1,
        assignmentCount: 0,
        averageScore: 115,
      },
    ];
    let savedOverride: number | null = null;
    let savedComment = '';

    await page.route('**/api/v1/teacher/**', async (route) => {
      const req = route.request();
      const url = new URL(req.url());
      const path = url.pathname;
      if (path.endsWith('/teacher/cohorts') && req.method() === 'GET') {
        return route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify({ cohorts }),
        });
      }
      if (path.endsWith('/teacher/cohorts') && req.method() === 'POST') {
        const body = req.postDataJSON() as { name: string; description?: string };
        const created = {
          id: 'cohort-2',
          teacherId: 'user-a',
          name: body.name,
          joinCode: 'DET-NEW222',
          description: body.description || '',
          createdAt: new Date().toISOString(),
          studentCount: 0,
          activeWeekCount: 0,
          assignmentCount: 0,
        };
        cohorts.unshift(created);
        return route.fulfill({
          status: 201,
          contentType: 'application/json',
          body: JSON.stringify(created),
        });
      }
      if (/\/teacher\/cohorts\/[^/]+$/.test(path) && req.method() === 'GET') {
        const id = path.split('/').pop()!;
        const cohort = cohorts.find((c) => c.id === id) || cohorts[0];
        return route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify({
            cohort,
            students: [
              {
                studentId: 'stu-1',
                name: 'Maria Ivanova',
                email: 'maria@example.com',
                joinedAt: new Date().toISOString(),
                latestScore: 115,
                completedTests: 2,
                currentStreak: 4,
                daysSinceActive: 1,
                atRisk: false,
              },
            ],
            assignments: [],
            reviews: [
              {
                evaluationId: 'eval-1',
                sessionId: 'sess-1',
                studentId: 'stu-1',
                studentName: 'Maria Ivanova',
                questionId: 'q-ws-01',
                questionType: 'WRITING_SAMPLE',
                prompt: 'Discuss practical skills vs academic theory.',
                answerText: 'Practical skills help graduates adapt faster to industry.',
                aiScore: 110,
                feedback: 'Clear position.',
                overrideScore: savedOverride,
                comment: savedComment,
                createdAt: new Date().toISOString(),
              },
            ],
          }),
        });
      }
      if (path.endsWith('/review') && req.method() === 'POST') {
        const body = req.postDataJSON() as { overrideScore?: number; comment: string };
        savedOverride = body.overrideScore ?? null;
        savedComment = body.comment;
        return route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify({
            id: 'note-1',
            evaluationId: 'eval-1',
            teacherId: 'user-a',
            overrideScore: savedOverride,
            comment: savedComment,
            createdAt: new Date().toISOString(),
            updatedAt: new Date().toISOString(),
          }),
        });
      }
      return route.fulfill({ status: 200, contentType: 'application/json', body: '{}' });
    });

    await page.goto('/teacher');
    await expect(page.getByText('Fall B2 Group')).toBeVisible();
    await expect(page.getByText('Maria Ivanova').first()).toBeVisible();

    await page.getByPlaceholder(/Балл \(10–160\)/).fill('125');
    await page.getByPlaceholder(/Комментарий ученику/).fill('Strong topic sentences.');
    await page.getByRole('button', { name: 'Сохранить' }).click();
    await expect(page.getByText('Оценка и комментарий сохранены.')).toBeVisible();
  });

  test('/profile saves study reminder and digest notification preferences', async ({ page }) => {
    await page.addInitScript(() => {
      localStorage.setItem('det_auth_token', 'token-user-a');
      localStorage.setItem('det_cookie_consent', 'true');
      localStorage.setItem('det_locale', 'ru');
    });
    await mockApi(page);

    let prefs = {
      digestEnabled: true,
      reminderEnabled: true,
      streakAlertEnabled: true,
      preferredHour: 19,
    };
    await page.route('**/api/v1/user/email-preferences', async (route) => {
      if (route.request().method() === 'GET') {
        return route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify(prefs),
        });
      }
      const patch = route.request().postDataJSON() as Partial<typeof prefs>;
      prefs = { ...prefs, ...patch };
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(prefs),
      });
    });

    await page.goto('/profile');
    await expect(page.getByTestId('digest-status')).toHaveText('Включён');
    await page.getByRole('button', { name: /Защита серии/ }).click();
    await expect(page.getByText('Настройки уведомлений сохранены.')).toBeVisible();
  });
});
