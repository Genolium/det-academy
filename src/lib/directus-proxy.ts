const READ_ONLY_COLLECTIONS = new Set([
  'theory_lessons',
  'institutions',
  'ad_banners',
  'vocabulary_publication',
]);

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const ITEM_ID_RE = /^[a-zA-Z0-9_-]{1,128}$/;
const FILTER_KEY_RE = /^filter(?:\[[a-zA-Z0-9_]+\]){1,4}$/;
const SORT_VALUE_RE = /^-?[a-zA-Z0-9_]+(?:,-?[a-zA-Z0-9_]+)*$/;
const BLOCKED_FILTER_SEGMENTS = new Set([
  'user_created',
  'user_updated',
  'password',
  'token',
  'secret',
  'email',
  'role',
  'directus_users',
]);
const ASSET_TRANSFORM_PARAM_KEYS = new Set([
  'width',
  'height',
  'fit',
  'quality',
  'format',
  'withoutEnlargement',
]);
const ITEM_ALLOWED_PARAM_KEYS = new Set([
  'limit',
  'offset',
  'page',
  'sort',
  'search',
  'meta',
]);
const BLOCKED_PARAM_ROOTS = new Set([
  'fields',
  'deep',
  'alias',
  'aggregate',
  'groupby',
  'export',
  'access_token',
  'version',
]);
const DANGEROUS_MIME_TYPES = new Set([
  'text/html',
  'application/xhtml+xml',
  'image/svg+xml',
  'application/javascript',
  'text/javascript',
  'application/ecmascript',
  'text/ecmascript',
  'application/xml',
  'text/xml',
]);
const ALLOWED_ASSET_EXACT_MIMES = new Set([
  'application/pdf',
  'application/json',
  'application/octet-stream',
  'application/font-woff',
  'application/font-woff2',
]);
const ALLOWED_ASSET_PREFIX_MIMES = ['image/', 'audio/', 'video/', 'font/'];

function isSafeSegment(segment: string): boolean {
  if (!segment || segment.length > 128) {
    return false;
  }
  if (segment === '.' || segment === '..') {
    return false;
  }
  if (
    segment.includes('.') ||
    segment.includes('/') ||
    segment.includes('\\') ||
    segment.includes('%') ||
    /[\x00-\x1f\x7f\s]/.test(segment)
  ) {
    return false;
  }
  return true;
}

export function validateDirectusPath(segments: string[]): string | null {
  if (!Array.isArray(segments) || segments.length < 2 || segments.length > 3) {
    return null;
  }
  if (!segments.every(isSafeSegment)) {
    return null;
  }

  const [kind, target, maybeId] = segments;
  if (kind === 'assets') {
    if (segments.length !== 2 || !UUID_RE.test(target)) {
      return null;
    }
    return `assets/${target}`;
  }

  if (kind === 'items') {
    if (!READ_ONLY_COLLECTIONS.has(target)) {
      return null;
    }
    if (maybeId !== undefined && !ITEM_ID_RE.test(maybeId)) {
      return null;
    }
    return maybeId !== undefined ? `items/${target}/${maybeId}` : `items/${target}`;
  }

  return null;
}

function queryKeyRoot(key: string): string {
  const bracketIdx = key.indexOf('[');
  const dotIdx = key.indexOf('.');
  let cut = key.length;
  if (bracketIdx !== -1) cut = Math.min(cut, bracketIdx);
  if (dotIdx !== -1) cut = Math.min(cut, dotIdx);
  return key.slice(0, cut).toLowerCase();
}

export function buildSafeDirectusUpstreamUrl(
  baseUrlRaw: string,
  safePath: string,
  incomingParams: URLSearchParams,
): URL | null {
  let baseUrl: URL;
  try {
    baseUrl = new URL(baseUrlRaw);
  } catch {
    return null;
  }
  if (baseUrl.protocol !== 'http:' && baseUrl.protocol !== 'https:') {
    return null;
  }

  const normalizedBasePath = baseUrl.pathname.replace(/\/+$/, '');
  const expectedPathname = `${normalizedBasePath}/${safePath}`;
  const upstream = new URL(expectedPathname, baseUrl.origin);

  if (upstream.origin !== baseUrl.origin || upstream.pathname !== expectedPathname) {
    return null;
  }

  const isAsset = safePath.startsWith('assets/');
  incomingParams.forEach((value, key) => {
    const root = queryKeyRoot(key);
    if (BLOCKED_PARAM_ROOTS.has(root)) {
      return;
    }
    if (/[\x00-\x1f\x7f]/.test(value) || value.length > 256) {
      return;
    }

    if (isAsset) {
      if (!ASSET_TRANSFORM_PARAM_KEYS.has(key) || !/^[a-zA-Z0-9_-]{1,32}$/.test(value)) {
        return;
      }
      if (key === 'width' || key === 'height') {
        const px = Number.parseInt(value, 10);
        if (!Number.isFinite(px) || px < 1) return;
        upstream.searchParams.set(key, String(Math.min(px, 2000)));
        return;
      }
      if (key === 'quality') {
        const q = Number.parseInt(value, 10);
        if (!Number.isFinite(q) || q < 1) return;
        upstream.searchParams.set(key, String(Math.min(q, 100)));
        return;
      }
      upstream.searchParams.append(key, value);
      return;
    }

    if (key === 'limit') {
      const parsed = Number.parseInt(value, 10);
      if (Number.isFinite(parsed) && parsed > 0) {
        upstream.searchParams.set('limit', String(Math.min(parsed, 100)));
      }
      return;
    }

    if (key === 'sort') {
      if (SORT_VALUE_RE.test(value)) {
        upstream.searchParams.append(key, value);
      }
      return;
    }

    if (FILTER_KEY_RE.test(key)) {
      const segments = Array.from(key.matchAll(/\[([a-zA-Z0-9_]+)\]/g), (m) => m[1].toLowerCase());
      if (segments.some((seg) => BLOCKED_FILTER_SEGMENTS.has(seg))) {
        return;
      }
      upstream.searchParams.append(key, value);
      return;
    }

    if (ITEM_ALLOWED_PARAM_KEYS.has(key)) {
      upstream.searchParams.append(key, value);
    }
  });

  return upstream;
}

export function isAllowedDirectusContentType(safePath: string, rawContentType: string): boolean {
  const mime = rawContentType.split(';')[0]?.trim().toLowerCase() ?? '';
  if (!mime || DANGEROUS_MIME_TYPES.has(mime)) {
    return false;
  }
  if (safePath.startsWith('items/')) {
    return mime === 'application/json' || mime.endsWith('+json');
  }
  if (ALLOWED_ASSET_EXACT_MIMES.has(mime)) {
    return true;
  }
  return ALLOWED_ASSET_PREFIX_MIMES.some((prefix) => mime.startsWith(prefix));
}
