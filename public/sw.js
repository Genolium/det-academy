const VERSION = 'v4';
const STATIC_CACHE = `det-static-${VERSION}`;
const PAGE_CACHE = `det-pages-${VERSION}`;
const API_CACHE_PREFIX = `det-api-${VERSION}-`;
const OFFLINE_URL = '/offline.html';
const STATIC_ASSETS = ['/manifest.webmanifest', OFFLINE_URL];

const PRIVATE_PAGE_PREFIXES = ['/dashboard', '/test', '/profile', '/admin', '/auth', '/teacher', '/arena'];

function isPrivatePagePath(pathname) {
  const normalized =
    pathname === '/en' ? '/' : pathname.startsWith('/en/') ? pathname.slice(3) : pathname;
  return PRIVATE_PAGE_PREFIXES.some(
    (prefix) => normalized === prefix || normalized.startsWith(`${prefix}/`)
  );
}

function isSensitiveResponse(response) {
  if (!response || !response.ok) return true;
  const cc = (response.headers.get('cache-control') || '').toLowerCase();
  return cc.includes('no-store') || cc.includes('private');
}

const CACHEABLE_API = [
  '/api/v1/vocabulary',
  '/api/v1/institutions',
  '/api/v1/banners',
  '/api/v1/arena/leaderboard',
];

function isCacheableApi(pathname) {
  return CACHEABLE_API.some((prefix) => pathname === prefix || pathname.startsWith(`${prefix}/`));
}

const MAX_STATIC_ENTRIES = 120;
const MAX_PAGE_ENTRIES = 40;
const MAX_API_ENTRIES = 60;

async function trimCache(cache, maxEntries) {
  try {
    const keys = await cache.keys();
    if (keys.length <= maxEntries) return;
    await Promise.all(keys.slice(0, keys.length - maxEntries).map((key) => cache.delete(key)));
  } catch {
    // Best-effort cache bound.
  }
}

function cacheNamespace(request) {
  const auth = request.headers.get('Authorization') || '';
  const token = auth.startsWith('Bearer ') ? auth.slice(7) : '';
  if (!token) return 'public';
  try {
    const payload = token.split('.')[1];
    if (!payload) return `token-${token.slice(-16)}`;
    const normalized = payload.replace(/-/g, '+').replace(/_/g, '/');
    const binary = atob(normalized + '='.repeat((4 - (normalized.length % 4)) % 4));
    const bytes = Uint8Array.from(binary, (char) => char.charCodeAt(0));
    const decoded = JSON.parse(new TextDecoder().decode(bytes));
    const id = decoded?.userId ?? decoded?.user_id ?? decoded?.sub;
    if (typeof id === 'string' && id) return `user-${id}`;
  } catch {
    // Fall through to an opaque token-based namespace.
  }
  return `token-${token.slice(-16)}`;
}

async function cacheApiResponse(request) {
  const cache = await caches.open(`${API_CACHE_PREFIX}${cacheNamespace(request)}`);
  const response = await fetch(request);
  if (!isSensitiveResponse(response) && (response.headers.get('content-type') || '').includes('application/json')) {
    cache
      .put(request, response.clone())
      .then(() => trimCache(cache, MAX_API_ENTRIES))
      .catch(() => {});
  }
  return response;
}

async function navigationResponse(request) {
  const url = new URL(request.url);
  if (isPrivatePagePath(url.pathname)) {
    try {
      return await fetch(request);
    } catch {
      const offline = await caches.match(OFFLINE_URL);
      return offline || Response.error();
    }
  }
  const cache = await caches.open(PAGE_CACHE);
  try {
    const response = await fetch(request);
    if (!isSensitiveResponse(response) && (response.headers.get('content-type') || '').includes('text/html')) {
      cache
        .put(request, response.clone())
        .then(() => trimCache(cache, MAX_PAGE_ENTRIES))
        .catch(() => {});
    }
    return response;
  } catch {
    const cachedPage = await cache.match(request, { ignoreSearch: true });
    if (cachedPage) return cachedPage;
    const offline = await caches.match(OFFLINE_URL);
    return offline || Response.error();
  }
}

self.addEventListener('install', (event) => {
  self.skipWaiting();
  event.waitUntil(caches.open(STATIC_CACHE).then((cache) => cache.addAll(STATIC_ASSETS)).catch(() => {}));
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys().then((keys) =>
      Promise.all(
        keys
          .filter((key) => key !== STATIC_CACHE && key !== PAGE_CACHE && !key.startsWith(API_CACHE_PREFIX))
          .map((key) => caches.delete(key))
      )
    )
  );
  self.clients.claim();
});

self.addEventListener('message', (event) => {
  if (event.data?.type !== 'CLEAR_OFFLINE_CACHES') return;
  event.waitUntil(
    caches.keys().then((keys) =>
      Promise.all(
        keys
          .filter((key) => key.startsWith('det-api-') || (event.data.clearPages && key.startsWith('det-pages-')))
          .map((key) => caches.delete(key))
      )
    )
  );
});

self.addEventListener('fetch', (event) => {
  const request = event.request;
  if (request.method !== 'GET') return;
  const url = new URL(request.url);
  if (url.origin !== self.location.origin) return;

  if (request.mode === 'navigate') {
    event.respondWith(navigationResponse(request));
    return;
  }

  if (url.pathname.startsWith('/api/')) {
    if (!isCacheableApi(url.pathname)) return;
    event.respondWith(
      cacheApiResponse(request).catch(async () => {
        const cache = await caches.open(`${API_CACHE_PREFIX}${cacheNamespace(request)}`);
        return (await cache.match(request)) || Response.error();
      })
    );
    return;
  }

  if (url.pathname === '/sw.js') return;

  const isStatic =
    url.pathname.startsWith('/_next/static/') ||
    /\.(?:css|js|svg|png|jpg|jpeg|webp|woff2?)$/.test(url.pathname);

  if (!isStatic) return;

  event.respondWith(
    caches.match(request).then((cached) => {
      if (cached) return cached;
      return fetch(request)
        .then((response) => {
          if (!isSensitiveResponse(response)) {
            const copy = response.clone();
            caches
              .open(STATIC_CACHE)
              .then((cache) => cache.put(request, copy).then(() => trimCache(cache, MAX_STATIC_ENTRIES)))
              .catch(() => {});
          }
          return response;
        })
        .catch(() => cached || Response.error());
    })
  );
});
