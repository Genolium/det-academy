# Yandex Metrika

Counter: **113844701** (public identifier, not a secret).
Site: `https://det-academy.ru`.

## What is installed

`src/components/analytics/YandexMetrika.tsx` renders at the very top of
`<body>` in `src/app/layout.tsx` on public routes (private routes `/auth`,
`/admin`, `/profile`, `/test`, `/dashboard`, `/teacher`, and `/arena` are
strictly excluded). It injects the official
`https://mc.yandex.ru/metrika/tag.js?id=113844701` loader once per document
and calls:

```js
ym(113844701, 'init', {
  ssr: true,
  webvisor: true,
  clickmap: true,
  ecommerce: 'dataLayer',
  referrer: document.referrer,
  url: sanitizeUrl(location.href),
  accurateTrackBounce: true,
  trackLinks: true,
});
```

Notes:

- `sanitizeUrl` preserves attribution parameters (`utm_*`, `yclid`) and the
  Metrika checker (`_ym_debug=1`) on public pages while stripping hash fragments
  and sensitive keys (`token`, `code`, `state`, `password`, `secret`, `key`, `email`).

- `webvisor`, `clickmap`, `ecommerce` and accurate bounce are also configured in
  the counter settings in the Metrika UI. The tag options enable the client
  side; the counter must not have these features disabled server-side.
- Ecommerce uses `window.dataLayer` (`ecommerce: 'dataLayer'`). The site does
  not ship GTM; future conversion code can push Metrika ecommerce objects into
  `window.dataLayer`.
- The App Router does not reload the document. After the first `init` pageview,
  route changes send `ym(113844701, 'hit', location.href, { title, referrer })`.
- The script element has `id="yandex-metrika"` and the loader checks
  `window.__detYandexMetrikaLoaded`; remounts and client navigations never
  inject a second copy.
- A `<noscript>` pixel is rendered **only** in always-on consent mode. Without
  JavaScript the consent banner cannot be shown, so the pixel is suppressed in
  the default consent-required mode.

### SSR

The root layout stays static (no `cookies()`/`headers()`), which keeps the SEO
pages prerenderable. The counter is therefore hydrated client-side, but the
initial hit is initialized with `ssr: true` together with the current `url` and
`referrer`, so the first pageview is attributed correctly. If the site later
moves consent to a cookie, the tag can be switched to `beforeInteractive` in the
root layout to place it in the initial HTML as well.

## Consent decision (default: `always` on public routes, opt-out honored)

By default (`NEXT_PUBLIC_YM_CONSENT_MODE=always`), Metrika loads immediately on
public routes so first-visit analytics and the Metrika UI checker (`?_ym_debug=1`)
work without requiring a prior banner click, while still respecting explicit
opt-out (`localStorage.det_cookie_consent === 'rejected'` when the visitor
clicks «Только необходимое»). Private routes (`/auth`, `/admin`, `/profile`,
`/test`, `/dashboard`, `/teacher`, `/arena`) never load Metrika.

### Strict opt-in mode

To delay loading until explicit banner acceptance (`det_cookie_consent === 'true'`),
set at build time:

```bash
NEXT_PUBLIC_YM_CONSENT_MODE=required
```

## Configuration

All variables are public (inlined into the client bundle at build time) and must
be present when `next build` runs.

| Variable | Default | Meaning |
| --- | --- | --- |
| `NEXT_PUBLIC_YM_ID` | `113844701` | Counter ID. Non-digits are stripped. |
| `NEXT_PUBLIC_YM_ENABLED` | unset | `true` forces the counter on outside production (local, e2e). `false` forces it off everywhere, including production. |
| `NEXT_PUBLIC_YM_CONSENT_MODE` | `always` | `always` = load immediately on public routes unless opted out. `required` = load only after explicit consent. |

Loading matrix:

| Environment | `NEXT_PUBLIC_YM_ENABLED` | Loads? |
| --- | --- | --- |
| production | unset | yes, after consent (or immediately with `CONSENT_MODE=always`) |
| production | `true` | yes, after consent |
| production | `false` | never |
| development / e2e | unset | never |
| development / e2e | `true` | yes, after consent |

### Force it locally

```bash
NEXT_PUBLIC_YM_ENABLED=true npm run dev
```

Then, in the browser devtools console:

```js
localStorage.setItem('det_cookie_consent', 'true');
location.reload();
```

Use a test counter if you do not want local traffic in production statistics.

## Disable

- Everywhere: build with `NEXT_PUBLIC_YM_ENABLED=false`.
- Outside production only: simply do not set `NEXT_PUBLIC_YM_ENABLED`.
- Emergency, no rebuild: block or remove the counter in the Metrika UI, or
  remove `https://mc.yandex.ru` from the CSP (this blocks the script but leaves
  the dead inline snippet in the bundle). Prefer the env switch.

## CSP

On public routes (`next.config.ts`), `https://mc.yandex.ru`,
`https://mc.yandex.com` (`wss://mc.yandex.ru` for Webvisor), and
`https://yastatic.net` are allowed in the relevant CSP directives, and
`frame-ancestors` allows `'self'` plus Yandex Metrika / Webvisor origins
(`metrika.yandex.ru`, `metrica.yandex.com`, `metrika.yandex.by`,
`metrika.yandex.kz`, `webvisor.com`, `*.webvisor.com`) so Click Map and
Webvisor playback work inside the Metrika UI.

Private app routes (`/dashboard`, `/test`, `/profile`, `/admin`, `/teacher`)
receive a strict nonce CSP with `frame-ancestors 'none'` and
`X-Frame-Options: DENY` from `src/proxy.ts` and never load the Metrika script.
`unsafe-eval` is **not** re-introduced.

## How to verify

1. Build/production-like run with the counter enabled and consent granted.
2. DevTools → Network, filter `mc.yandex.ru`. Expected:
   - `tag.js` loads once (200);
   - Webvisor/`watch` requests follow;
   - no request at all while consent is missing/rejected.
3. DevTools → Console:
   ```js
   typeof window.ym;        // "function"
   window.ym.a;             // queued init call with id 113844701
   ```
4. Navigate between pages: `window.ym.a` must still contain exactly one `init`
   call; a `hit` call appears for the new URL.
5. Metrika UI → real-time report should show the visit.
6. Automated checks:
   ```bash
   npx playwright test -c playwright.metrika.config.ts
   ```
   The test aborts all `mc.yandex.ru` requests, so it never sends real hits.

## Cookie banner alignment

`src/lib/translations.ts` (`cookie.text`) explicitly states that the site uses
cookies and Yandex Metrika for functionality and analytics, matching the default
`NEXT_PUBLIC_YM_CONSENT_MODE=always` behaviour with explicit opt-out via
«Только необходимое» / «Essential only».
