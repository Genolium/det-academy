'use client';

import { useCallback, useEffect, useRef, useState } from 'react';

interface Options {
  sessionId?: string | null;
  questionKey?: string | null;
  value: string;
  onRestore?: (draft: string) => void;
}

const MAX_DRAFT_AGE_MS = 6 * 60 * 60 * 1000;

function draftStorageKey(sessionId?: string | null, questionKey?: string | null): string {
  return `det_writing_draft:${sessionId || 'local'}:${questionKey || 'default'}`;
}

export function useWritingDraftAutosave({ sessionId, questionKey, value, onRestore }: Options) {
  const [savedAt, setSavedAt] = useState<string | null>(null);
  const valueRef = useRef(value);
  const lastSavedValueRef = useRef<string | null>(null);
  const clearedRef = useRef(false);
  const onRestoreRef = useRef(onRestore);

  useEffect(() => {
    valueRef.current = value;
    if (value.trim().length > 0) {
      clearedRef.current = false;
    }
  }, [value]);

  useEffect(() => {
    onRestoreRef.current = onRestore;
  }, [onRestore]);

  useEffect(() => {
    if (typeof window === 'undefined' || !questionKey) return;
    lastSavedValueRef.current = null;
    clearedRef.current = false;
    try {
      const raw = localStorage.getItem(draftStorageKey(sessionId, questionKey));
      if (!raw) return;
      const parsed = JSON.parse(raw) as { text?: string; updatedAt?: number };
      if (
        typeof parsed.text === 'string' &&
        parsed.text.trim().length > 0 &&
        typeof parsed.updatedAt === 'number' &&
        Date.now() - parsed.updatedAt <= MAX_DRAFT_AGE_MS
      ) {
        lastSavedValueRef.current = parsed.text;
        onRestoreRef.current?.(parsed.text);
        setSavedAt(new Date(parsed.updatedAt).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' }));
      }
    } catch {}
  }, [sessionId, questionKey]);

  const flush = useCallback(() => {
    if (typeof window === 'undefined' || !questionKey || clearedRef.current) return;
    const text = valueRef.current;
    if (text === lastSavedValueRef.current) return;
    if (!text.trim()) return;
    const now = Date.now();
    try {
      localStorage.setItem(
        draftStorageKey(sessionId, questionKey),
        JSON.stringify({ text, updatedAt: now })
      );
      lastSavedValueRef.current = text;
      setSavedAt(new Date(now).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' }));
    } catch {}
  }, [sessionId, questionKey]);

  useEffect(() => {
    if (typeof window === 'undefined' || !questionKey) return;
    const interval = setInterval(flush, 5000);
    const onPageHide = () => flush();
    window.addEventListener('pagehide', onPageHide);
    return () => {
      clearInterval(interval);
      window.removeEventListener('pagehide', onPageHide);
      flush();
    };
  }, [flush, questionKey]);

  const clearDraft = useCallback(() => {
    if (typeof window === 'undefined' || !questionKey) return;
    clearedRef.current = true;
    try {
      localStorage.removeItem(draftStorageKey(sessionId, questionKey));
      lastSavedValueRef.current = null;
      setSavedAt(null);
    } catch {}
  }, [sessionId, questionKey]);

  return { savedAt, clearDraft };
}
