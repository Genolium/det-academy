'use client';

import { useEffect, useRef } from 'react';
import { usePathname } from 'next/navigation';
import { useSettingsStore } from '@/store/useSettingsStore';
import type { Locale } from '@/lib/translations';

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
  }, [locale]);

  return null;
};
