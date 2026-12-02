import { api, ApiError } from '@/lib/api';

const STORAGE_PREFIX = 'det_srs_outbox_v1_';
const TTL_MS = 7 * 24 * 60 * 60 * 1000;
const flushInFlight = new Map<string, Promise<number>>();
const submitInFlight = new Set<string>();
let seqCounter = 0;

interface QueuedReview {
  cardId: string;
  quality: number;
  queuedAt: number;
  seq?: number;
}

type Outbox = Record<string, QueuedReview>;

function storageKey(userId: string): string {
  return `${STORAGE_PREFIX}${userId}`;
}

function readOutbox(userId: string): Outbox {
  if (typeof window === 'undefined' || !userId) return {};
  try {
    const raw = localStorage.getItem(storageKey(userId));
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object') return {};
    const now = Date.now();
    const fresh: Outbox = {};
    for (const [k, item] of Object.entries(parsed as Outbox)) {
      if (item && now - (item.queuedAt || 0) <= TTL_MS) fresh[k] = item;
    }
    return fresh;
  } catch {
    return {};
  }
}

function writeOutbox(userId: string, outbox: Outbox): void {
  if (typeof window === 'undefined' || !userId) return;
  try {
    localStorage.setItem(storageKey(userId), JSON.stringify(outbox));
  } catch {}
}

function isPermanentSRSRejection(err: unknown): boolean {
  if (!(err instanceof ApiError)) return false;
  if (err.status >= 500 || err.status === 0) return false;
  if (err.status === 401 || err.status === 408 || err.status === 429) return false;
  if (err.status === 403 && err.code === 'csrf_invalid') return false;
  if (err.status === 400 && !err.code) return false;
  return err.status >= 400 && err.status < 500;
}

function removeIfUnchanged(userId: string, cardId: string, queuedAt: number, seq: number): void {
  const latest = readOutbox(userId);
  const current = latest[cardId];
  if (current && current.queuedAt === queuedAt && (current.seq ?? 0) === seq) {
    delete latest[cardId];
    writeOutbox(userId, latest);
  }
}

export function getQueuedSRSReviews(userId: string): number {
  return Object.keys(readOutbox(userId)).length;
}

/**
 * Queues the latest review for a card, then tries to sync. Re-reads outbox
 * after the network await so concurrent reviews on other cards are preserved.
 */
export async function submitOrQueueSRSReview(
  userId: string,
  cardId: string,
  quality: number
): Promise<{ synced: boolean }> {
  if (!userId || !cardId) return { synced: false };
  const queuedAt = Date.now();
  const seq = ++seqCounter;
  const outbox = readOutbox(userId);
  outbox[cardId] = { cardId, quality, queuedAt, seq };
  writeOutbox(userId, outbox);
  const cardKey = `${userId}:${cardId}`;
  submitInFlight.add(cardKey);
  try {
    await api.reviewSRSCard(cardId, quality);
    removeIfUnchanged(userId, cardId, queuedAt, seq);
    return { synced: true };
  } catch (err) {
    if (isPermanentSRSRejection(err)) {
      removeIfUnchanged(userId, cardId, queuedAt, seq);
    }
    return { synced: false };
  } finally {
    submitInFlight.delete(cardKey);
  }
}

export async function flushSRSOutbox(userId: string): Promise<number> {
  if (!userId || typeof navigator === 'undefined' || !navigator.onLine) {
    return getQueuedSRSReviews(userId);
  }
  const existing = flushInFlight.get(userId);
  if (existing) return existing;

  const task = (async () => {
    const entries = Object.entries(readOutbox(userId));
    for (const [cardId, review] of entries) {
      if (submitInFlight.has(`${userId}:${cardId}`)) continue;
      try {
        await api.reviewSRSCard(review.cardId, review.quality);
        removeIfUnchanged(userId, cardId, review.queuedAt, review.seq ?? 0);
      } catch (err) {
        if (isPermanentSRSRejection(err)) {
          removeIfUnchanged(userId, cardId, review.queuedAt, review.seq ?? 0);
        }
      }
    }
    return getQueuedSRSReviews(userId);
  })().finally(() => {
    flushInFlight.delete(userId);
  });

  flushInFlight.set(userId, task);
  return task;
}

export function clearSRSOutbox(userId: string): void {
  if (typeof window === 'undefined' || !userId) return;
  try {
    localStorage.removeItem(storageKey(userId));
  } catch {}
}
