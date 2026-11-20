import { test, expect } from '@playwright/test';
import { mockApi } from './mocks';

test('practice drill renders the exact server assignment, reveals answer, and loads next example', async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('det_auth_token', 'token-user-a');
    localStorage.setItem('det_cookie_consent', 'true');
  });
  await mockApi(page);

  const assignmentRequests: string[] = [];
  await page.route('**/api/v1/user/practice/assignment*', (route) => {
    const url = route.request().url();
    assignmentRequests.push(url);
    if (url.includes('exclude=q-rs-server')) {
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          assignmentId: 'asgn-server-2',
          questionId: 'q-rs-server-2',
          questionType: 'READ_SELECT',
          difficultyBand: 'B1',
          contentPayload: { word: 'disflown' },
          timeLimitSec: 5,
          createdAt: '2026-10-29T10:01:00Z',
        }),
      });
    }
    return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        assignmentId: 'asgn-server-1',
        questionId: 'q-rs-server',
        questionType: 'READ_SELECT',
        difficultyBand: 'B2',
        contentPayload: { word: 'meticulous' },
        timeLimitSec: 5,
        createdAt: '2026-10-29T10:00:00Z',
      }),
    });
  });

  const submitted: Array<Record<string, unknown>> = [];
  await page.route('**/api/v1/user/practice/attempts', (route) => {
    const body = route.request().postDataJSON() as Record<string, unknown>;
    submitted.push(body);
    if (body.assignmentId === 'asgn-server-2') {
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          id: 'attempt-2',
          assignmentId: 'asgn-server-2',
          questionId: 'q-rs-server-2',
          questionType: 'READ_SELECT',
          isCorrect: true,
          score: 1,
          correctAnswer: 'no',
          correctAnswers: { isReal: false },
          timeSpentSec: 2,
          createdAt: '2026-10-29T10:01:05Z',
        }),
      });
    }
    return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        id: 'attempt-1',
        assignmentId: 'asgn-server-1',
        questionId: 'q-rs-server',
        questionType: 'READ_SELECT',
        isCorrect: false,
        score: 0,
        correctAnswer: 'yes',
        correctAnswers: { isReal: true },
        timeSpentSec: 3,
        createdAt: '2026-10-29T10:00:05Z',
      }),
    });
  });

  await page.goto('/practice?drill=read-and-select');
  const panel = page.getByTestId('server-assignment');
  await expect(panel).toBeVisible();
  await expect(panel.getByText('meticulous')).toBeVisible();
  await expect(panel.getByText('Серверное задание')).toBeVisible();

  await panel.getByRole('button', { name: 'Псевдослово' }).click();
  await panel.getByRole('button', { name: 'Проверить на сервере' }).click();

  await expect(panel.getByText(/Результат подтверждён сервером: 0%/)).toBeVisible();
  const feedback = panel.getByTestId('server-answer-feedback');
  await expect(feedback).toBeVisible();
  await expect(feedback).toContainText('meticulous');
  await expect(feedback).toContainText('Реальное английское слово');

  const nextBtn = panel.getByTestId('next-server-assignment');
  await expect(nextBtn).toBeVisible();
  await nextBtn.click();

  await expect(panel.getByText('disflown')).toBeVisible();
  await expect(panel.getByText('Решено: 1')).toBeVisible();
  await expect(panel.getByTestId('server-answer-feedback')).toHaveCount(0);

  await panel.getByRole('button', { name: 'Псевдослово' }).click();
  await panel.getByRole('button', { name: 'Проверить на сервере' }).click();

  await expect(panel.getByText(/Результат подтверждён сервером: 100%/)).toBeVisible();
  await expect(panel.getByTestId('server-answer-feedback')).toContainText('Псевдослово (ловушка DET)');
  await expect(panel.getByText('Решено: 2')).toBeVisible();

  expect(assignmentRequests.some((url) => url.includes('exclude=q-rs-server'))).toBe(true);
  expect(submitted).toHaveLength(2);
  expect(submitted[0]).toMatchObject({
    assignmentId: 'asgn-server-1',
    questionType: 'READ_SELECT',
    userResponse: { isReal: false },
  });
  expect(submitted[1]).toMatchObject({
    assignmentId: 'asgn-server-2',
    questionType: 'READ_SELECT',
    userResponse: { isReal: false },
  });
});

test('fill-in-the-blanks and c-test reveal exact answers and normalize legacy payloads', async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('det_auth_token', 'token-user-a');
    localStorage.setItem('det_cookie_consent', 'true');
  });
  await mockApi(page);

  await page.route('**/api/v1/user/practice/assignment*', (route) => {
    const url = route.request().url();
    if (url.includes('type=FILL_BLANKS')) {
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          assignmentId: 'asgn-fb-1',
          questionId: 'q-fb-01',
          questionType: 'FILL_BLANKS',
          difficultyBand: 'B1',
          contentPayload: {
            sentence: 'The research team made a breakthrough in renewable en____ yesterday.',
            prefix: 'en',
            length: 4,
          },
          timeLimitSec: 20,
          createdAt: '2026-10-29T10:00:00Z',
        }),
      });
    }
    return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        assignmentId: 'asgn-ct-1',
        questionId: 'q-ct-01',
        questionType: 'C_TEST',
        difficultyBand: 'B2',
        contentPayload: {
          text: 'Architects now inc________ sustainable materials.',
          damagedTokens: [{ prefix: 'inc', missingLength: 8 }],
        },
        timeLimitSec: 180,
        createdAt: '2026-10-29T10:00:00Z',
      }),
    });
  });

  await page.route('**/api/v1/user/practice/attempts', (route) => {
    const body = route.request().postDataJSON() as Record<string, unknown>;
    if (body.assignmentId === 'asgn-fb-1') {
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          id: 'att-fb-1',
          assignmentId: 'asgn-fb-1',
          questionId: 'q-fb-01',
          questionType: 'FILL_BLANKS',
          isCorrect: false,
          score: 0,
          correctAnswer: 'energy',
          correctAnswers: { fullWord: 'energy', missingLetters: 'ergy' },
          timeSpentSec: 4,
          createdAt: '2026-10-29T10:00:05Z',
        }),
      });
    }
    return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        id: 'att-ct-1',
        assignmentId: 'asgn-ct-1',
        questionId: 'q-ct-01',
        questionType: 'C_TEST',
        isCorrect: true,
        score: 1,
        correctAnswer: 'orporate',
        correctAnswers: { answers: ['orporate'] },
        timeSpentSec: 10,
        createdAt: '2026-10-29T10:00:10Z',
      }),
    });
  });

  await page.goto('/practice?drill=fill-in-the-blanks');
  const fibPanel = page.getByTestId('server-assignment');
  await expect(fibPanel).toContainText('renewable');
  await fibPanel.getByRole('textbox').fill('able');
  await fibPanel.getByRole('button', { name: 'Проверить на сервере' }).click();
  await expect(fibPanel.getByTestId('server-answer-feedback')).toContainText('energy');
  await expect(fibPanel.getByTestId('next-server-assignment')).toBeVisible();

  await page.goto('/practice?drill=read-and-complete');
  const ctPanel = page.getByTestId('server-assignment');
  await expect(ctPanel).toContainText('Architects now');
  await ctPanel.getByRole('textbox').fill('orporate');
  await ctPanel.getByRole('button', { name: 'Проверить на сервере' }).click();
  await expect(ctPanel.getByTestId('server-answer-feedback')).toContainText('incorporate');
});
