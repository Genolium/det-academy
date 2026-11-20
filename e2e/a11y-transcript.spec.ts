import { test, expect } from '@playwright/test';
import { mockApi, TEST_ATTEMPT_ID } from './mocks';

test('listening dictation keeps accessible controls without leaking the answer transcript', async ({ page }) => {
  await page.addInitScript((attemptId) => {
    localStorage.setItem('det_auth_token', 'token-user-a');
    localStorage.setItem('det_cookie_consent', 'true');
    localStorage.setItem(
      'det_active_test_attempt_v2',
      JSON.stringify({ sessionId: attemptId, finalizing: false, updatedAt: Date.now() })
    );
  }, TEST_ATTEMPT_ID);
  await mockApi(page, {
    sessionStage: 'LISTEN_TYPE',
    sessionQuestions: [
      {
        id: 'lt-1',
        type: 'LISTEN_TYPE',
        difficultyBand: 'B1',
        contentPayload: { audioSentence: 'The library closes at nine.', playsAllowed: 3 },
        timeLimitSec: 60,
      },
    ],
  });

  await page.goto('/test/session');
  await expect(page.getByLabel('Type the statement that you hear')).toBeVisible();
  await expect(page.getByRole('button', { name: /Воспроизвести|Играет|Play/i })).toBeVisible();
  await expect(page.getByText('Показать транскрипт (для доступности)')).toHaveCount(0);
  await expect(page.getByText('The library closes at nine.')).toHaveCount(0);
});
