import { create } from 'zustand';
import { Locale } from '@/lib/translations';

interface SettingsState {
  locale: Locale;
  setLocale: (locale: Locale) => void;
  cookieConsentAccepted: boolean;
  setCookieConsentAccepted: (accepted: boolean) => void;
  soundEnabled: boolean;
  setSoundEnabled: (enabled: boolean) => void;
  strictMode: boolean;
  setStrictMode: (enabled: boolean) => void;
}

function safeSetItem(key: string, value: string): void {
  if (typeof window === 'undefined') return;
  try {
    localStorage.setItem(key, value);
  } catch {
    // Ignore storage quota or private-mode restrictions.
  }
}

export const useSettingsStore = create<SettingsState>((set) => ({
  locale: 'ru',
  setLocale: (locale) => {
    safeSetItem('det_locale', locale);
    set({ locale });
  },
  cookieConsentAccepted: false,
  setCookieConsentAccepted: (accepted) => {
    safeSetItem('det_cookie_consent', accepted ? 'true' : 'rejected');
    set({ cookieConsentAccepted: accepted });
  },
  soundEnabled: true,
  setSoundEnabled: (enabled) => set({ soundEnabled: enabled }),
  strictMode: false,
  setStrictMode: (enabled) => {
    safeSetItem('det_strict_mode', enabled ? 'true' : 'false');
    set({ strictMode: enabled });
  },
}));
