'use client';

import { useEffect, useRef } from 'react';
import { usePathname } from 'next/navigation';
import { useSettingsStore } from '@/store/useSettingsStore';
import type { Locale } from '@/lib/translations';

const EN_ROUTE_TITLES: Record<string, string> = {
  '/': 'DET Academy | Free Duolingo English Test Prep Platform',
  '/theory': 'Test Formats & Strategies | DET Academy',
  '/practice': 'Interactive Practice Hub | DET Academy',
  '/practice/typing': 'Blind Typing Trainer | DET Academy',
  '/practice/flashcards': 'Spaced Repetition Vocabulary | DET Academy',
  '/practice/pronunciation': 'Pronunciation Lab | DET Academy',
  '/vocabulary': 'Academic Vocabulary & DET Traps | DET Academy',
  '/institutions': 'Universities Accepting DET | DET Academy',
  '/diagnostic': 'Adaptive Score Diagnostic | DET Academy',
  '/test': 'Practice Mock Exam | DET Academy',
  '/dashboard': 'Learning Dashboard | DET Academy',
  '/profile': 'Profile & Settings | DET Academy',
  '/teacher': 'Teacher & School Portal | DET Academy',
  '/methodology': 'Scoring Methodology | DET Academy',
  '/verify': 'Certificate Verification | DET Academy',
  '/privacy': 'Privacy Policy | DET Academy',
};

export const LocaleSync: React.FC = () => {
  const pathname = usePathname();
  const { locale, setLocale } = useSettingsStore();
  const initializedRef = useRef(false);

  useEffect(() => {
    try {
      const pathIsEnglish = pathname === '/en' || pathname.startsWith('/en/');
      if (pathIsEnglish) {
        if (useSettingsStore.getState().locale !== 'en') setLocale('en');
        initializedRef.current = true;
        return;
      }
      const requested = new URLSearchParams(window.location.search).get('lang');
      if (requested === 'ru' || requested === 'en') {
        if (useSettingsStore.getState().locale !== requested) setLocale(requested as Locale);
        initializedRef.current = true;
        return;
      }
      if (!initializedRef.current) {
        initializedRef.current = true;
        const stored = localStorage.getItem('det_locale');
        if ((stored === 'ru' || stored === 'en') && stored !== useSettingsStore.getState().locale) {
          setLocale(stored as Locale);
        }
      }
    } catch {
      // Storage may be unavailable in restricted contexts.
    }
  }, [pathname, setLocale]);

  useEffect(() => {
    document.documentElement.lang = locale;
    if (locale === 'en') {
      const normalized =
        pathname === '/en' ? '/' : pathname.startsWith('/en/') ? pathname.slice(3) : pathname;
      const localizedTitle = EN_ROUTE_TITLES[normalized];
      if (localizedTitle) {
        document.title = localizedTitle;
      }
    }
  }, [locale, pathname]);

  return null;
};
