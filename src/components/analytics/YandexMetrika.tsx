'use client';

import Script from 'next/script';
import { useEffect, useRef, useState } from 'react';
import { usePathname } from 'next/navigation';
import { useSettingsStore } from '@/store/useSettingsStore';

/**
 * Yandex Metrika counter for the public site.
 *
 * Loading rules (see docs/metrika.md):
 *  - never in development/CI unless NEXT_PUBLIC_YM_ENABLED=true;
 *  - never on private routes (/auth, /admin, /profile, /test, /dashboard, /teacher, /arena);
 *  - by default (`NEXT_PUBLIC_YM_CONSENT_MODE=always`) loads immediately on
 *    public routes unless the visitor explicitly opted out (`det_cookie_consent === 'rejected'`);
 *  - `NEXT_PUBLIC_YM_CONSENT_MODE=required` waits for explicit opt-in (`det_cookie_consent === 'true'`).
 *
 * The tag is injected exactly once per document. Client-side navigations are
 * tracked with an explicit `ym(..., 'hit', ...)` because the App Router never
 * reloads the document.
 */

const DEFAULT_COUNTER_ID = '113844701';
const CONSENT_STORAGE_KEY = 'det_cookie_consent';
const TAG_BASE_URL = 'https://mc.yandex.ru/metrika/tag.js';
const PRIVATE_ROUTE_PREFIXES = ['/auth', '/admin', '/profile', '/test', '/dashboard', '/teacher', '/arena'];
const SENSITIVE_QUERY_KEYS = [
  'token',
  'access_token',
  'refresh_token',
  'id_token',
  'code',
  'state',
  'password',
  'secret',
  'key',
  'api_key',
  'email',
];

function isPrivateRoute(pathname: string | null): boolean {
  if (!pathname) return false;
  const normalized = pathname === '/en' ? '/' : pathname.startsWith('/en/') ? pathname.slice(3) : pathname;
  return PRIVATE_ROUTE_PREFIXES.some(
    (prefix) => normalized === prefix || normalized.startsWith(`${prefix}/`)
  );
}

function sanitizePublicUrl(rawHref: string): string {
  try {
    const parsed = new URL(rawHref);
    parsed.hash = '';
    for (const key of Array.from(parsed.searchParams.keys())) {
      if (SENSITIVE_QUERY_KEYS.includes(key.toLowerCase())) {
        parsed.searchParams.delete(key);
      }
    }
    return parsed.toString();
  } catch {
    return rawHref.split('#')[0];
  }
}

export const YANDEX_METRIKA_ID =
  (process.env.NEXT_PUBLIC_YM_ID || DEFAULT_COUNTER_ID).replace(/\D/g, '') || DEFAULT_COUNTER_ID;
const YANDEX_METRIKA_NUMERIC_ID = Number(YANDEX_METRIKA_ID);

const COUNTER_ENABLED =
  process.env.NEXT_PUBLIC_YM_ENABLED === 'false'
    ? false
    : process.env.NODE_ENV === 'production' || process.env.NEXT_PUBLIC_YM_ENABLED === 'true';

const CONSENT_MODE: 'required' | 'always' =
  process.env.NEXT_PUBLIC_YM_CONSENT_MODE === 'required' ? 'required' : 'always';

declare global {
  interface Window {
    ym?: ((...args: unknown[]) => void) & { a?: unknown[]; l?: number };
    __detYandexMetrikaLoaded?: boolean;
  }
}

function buildCounterSnippet(counterId: string): string {
  const numericId = Number(counterId);
  const tagUrl = `${TAG_BASE_URL}?id=${counterId}`;
  // Same loader as the official snippet (tag.js?id=...), wrapped in an
  // idempotency guard so a React remount (StrictMode, error boundary recovery)
  // never injects twice. Strips hash fragments and sensitive token params while
  // preserving attribution (utm_*, yclid) and Metrika debugger (_ym_debug).
  return `
(function () {
  if (window.__detYandexMetrikaLoaded) return;
  window.__detYandexMetrikaLoaded = true;
  var sensitiveKeys = ${JSON.stringify(SENSITIVE_QUERY_KEYS)};
  function sanitizeUrl(raw) {
    try {
      var u = new URL(raw);
      u.hash = '';
      var keys = [];
      u.searchParams.forEach(function (_, k) { keys.push(k); });
      for (var i = 0; i < keys.length; i++) {
        if (sensitiveKeys.indexOf(keys[i].toLowerCase()) !== -1) {
          u.searchParams.delete(keys[i]);
        }
      }
      return u.toString();
    } catch (err) {
      return raw.split('#')[0];
    }
  }
  (function (m, e, t, r, i, k, a) {
    m[i] = m[i] || function () { (m[i].a = m[i].a || []).push(arguments); };
    m[i].l = 1 * new Date();
    for (var j = 0; j < document.scripts.length; j++) {
      if (document.scripts[j].src === r) { return; }
    }
    k = e.createElement(t);
    a = e.getElementsByTagName(t)[0];
    k.async = 1;
    k.src = r;
    a.parentNode.insertBefore(k, a);
  })(window, document, 'script', ${JSON.stringify(tagUrl)}, 'ym');
  ym(${numericId}, 'init', {
    ssr: true,
    webvisor: true,
    clickmap: true,
    ecommerce: 'dataLayer',
    referrer: document.referrer,
    url: sanitizeUrl(location.href),
    accurateTrackBounce: true,
    trackLinks: true
  });
})();
`;
}

export function YandexMetrika() {
  const pathname = usePathname();
  const storeConsent = useSettingsStore((state) => state.cookieConsentAccepted);
  const [consentState, setConsentState] = useState<'unknown' | 'accepted' | 'rejected'>('unknown');
  const [mounted, setMounted] = useState(false);
  const lastTrackedPathname = useRef(pathname);
  const lastTrackedUrl = useRef<string | null>(null);

  useEffect(() => {
    const readConsent = (): 'unknown' | 'accepted' | 'rejected' => {
      try {
        const val = window.localStorage.getItem(CONSENT_STORAGE_KEY);
        if (val === 'true') return 'accepted';
        if (val === 'rejected') return 'rejected';
        return 'unknown';
      } catch {
        return 'unknown';
      }
    };
    const sync = () => setConsentState(readConsent());

    sync();
    setMounted(true);
    lastTrackedUrl.current = sanitizePublicUrl(window.location.href);
    window.addEventListener('storage', sync);
    // Allows a future consent UI (or a consent manager) to notify us directly.
    window.addEventListener('det:cookie-consent', sync);
    return () => {
      window.removeEventListener('storage', sync);
      window.removeEventListener('det:cookie-consent', sync);
    };
  }, []);

  const explicitlyRejected = mounted && consentState === 'rejected' && !storeConsent;
  const consentGranted =
    CONSENT_MODE === 'always'
      ? mounted && !explicitlyRejected
      : storeConsent || (mounted && consentState === 'accepted');
  const blockedRoute = isPrivateRoute(pathname);
  const active = COUNTER_ENABLED && consentGranted && !blockedRoute;

  // App Router navigations do not reload the document, so the initial `init`
  // pageview must be followed by manual hits. The first render is skipped: the
  // counter already counted it (ssr: true / url at init time). Hash fragments
  // and sensitive token query keys are stripped while UTM and _ym_debug survive.
  useEffect(() => {
    if (!active || lastTrackedPathname.current === pathname) return;
    if (typeof window.ym !== 'function') return;
    const prevUrl = lastTrackedUrl.current || document.referrer;
    const cleanUrl = sanitizePublicUrl(window.location.href);
    lastTrackedPathname.current = pathname;
    lastTrackedUrl.current = cleanUrl;
    window.ym(YANDEX_METRIKA_NUMERIC_ID, 'hit', cleanUrl, {
      title: document.title,
      referrer: prevUrl,
    });
  }, [active, pathname]);

  if (!active) return null;

  return (
    <>
      <Script id="yandex-metrika" strategy="afterInteractive">
        {buildCounterSnippet(YANDEX_METRIKA_ID)}
      </Script>
      {/*
        The pixel only works without JavaScript, where the consent banner cannot
        be shown. It is therefore rendered only in the explicit always-on mode.
      */}
      {CONSENT_MODE === 'always' ? (
        <noscript>
          <div>
            {/* eslint-disable-next-line @next/next/no-img-element -- tracking pixel, next/image cannot render inside noscript */}
            <img
              src={`https://mc.yandex.ru/watch/${YANDEX_METRIKA_ID}`}
              style={{ position: 'absolute', left: '-9999px' }}
              alt=""
            />
          </div>
        </noscript>
      ) : null}
    </>
  );
}

export default YandexMetrika;
