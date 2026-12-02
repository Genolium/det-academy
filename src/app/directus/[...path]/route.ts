import { NextRequest } from 'next/server';

/**
 * Same-origin proxy for the Directus CMS.
 *
 * The browser never talks to a separate CMS hostname: it calls `/directus/...`
 * on the application origin and this handler forwards the request to the CMS
 * container over the internal network. That keeps the site working when the
 * nginx server block for the CMS subdomain is not deployed and avoids browser
 * TLS warnings for a hostname that is not covered by the certificate.
 *
 * Only read requests for public content are proxied. Everything else is
 * rejected so the origin cannot be used as an open proxy for the CMS admin
 * API.
 */

export const dynamic = 'force-dynamic';

import {
  buildSafeDirectusUpstreamUrl,
  isAllowedDirectusContentType,
  validateDirectusPath,
} from '@/lib/directus-proxy';

const UPSTREAM_TIMEOUT_MS = 4_000;
const MAX_UPSTREAM_BYTES = 10 * 1024 * 1024; // 10 MB cap to prevent OOM in 768 MB container

async function readBoundedBody(response: Response, maxBytes: number): Promise<Uint8Array | null> {
  if (!response.body) {
    const buf = new Uint8Array(await response.arrayBuffer());
    return buf.byteLength > maxBytes ? null : buf;
  }
  const reader = response.body.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;
  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      if (!value) continue;
      total += value.byteLength;
      if (total > maxBytes) {
        await reader.cancel().catch(() => {});
        return null;
      }
      chunks.push(value);
    }
  } finally {
    reader.releaseLock();
  }
  const combined = new Uint8Array(total);
  let offset = 0;
  for (const chunk of chunks) {
    combined.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return combined;
}

function directusBaseUrl(): string {
  const internal = process.env.DIRECTUS_INTERNAL_URL?.trim();
  if (internal) {
    return internal.replace(/\/+$/, '');
  }
  const publicUrl = process.env.NEXT_PUBLIC_DIRECTUS_URL?.trim() || '';
  if (publicUrl.startsWith('http://') || publicUrl.startsWith('https://')) {
    return publicUrl.replace(/\/+$/, '');
  }
  return '';
}

async function proxy(request: NextRequest, path: string[]): Promise<Response> {
  const base = directusBaseUrl();
  if (!base) {
    return Response.json(
      { error: 'cms_unavailable', message: 'DIRECTUS_INTERNAL_URL is not configured' },
      { status: 503, headers: { 'Cache-Control': 'no-store' } },
    );
  }

  const safePath = validateDirectusPath(path);
  if (!safePath) {
    return Response.json(
      { error: 'forbidden', message: 'path is not proxied' },
      { status: 403, headers: { 'Cache-Control': 'no-store' } },
    );
  }

  const upstream = buildSafeDirectusUpstreamUrl(base, safePath, request.nextUrl.searchParams);
  if (!upstream) {
    return Response.json(
      { error: 'forbidden', message: 'invalid directus upstream target' },
      { status: 403, headers: { 'Cache-Control': 'no-store' } },
    );
  }

  const headers: Record<string, string> = { Accept: 'application/json' };
  const token = process.env.DIRECTUS_TOKEN || process.env.DIRECTUS_STATIC_TOKEN;
  if (token) {
    headers.Authorization = `Bearer ${token}`;
  }

  const method = request.method === 'HEAD' ? 'HEAD' : 'GET';

  try {
    const response = await fetch(upstream.toString(), {
      method,
      headers,
      signal: AbortSignal.timeout(UPSTREAM_TIMEOUT_MS),
      cache: 'no-store',
      redirect: 'manual',
    });

    if (response.status >= 300 && response.status < 400) {
      await response.body?.cancel().catch(() => {});
      return Response.json(
        { error: 'cms_unavailable', message: 'cms redirect rejected' },
        { status: 502, headers: { 'Cache-Control': 'no-store' } },
      );
    }

    const fallbackContentType = safePath.startsWith('assets/')
      ? 'application/octet-stream'
      : 'application/json';
    const contentType = response.headers.get('content-type') || fallbackContentType;

    if (!isAllowedDirectusContentType(safePath, contentType)) {
      await response.body?.cancel().catch(() => {});
      if (response.ok) {
        return Response.json(
          { error: 'unsupported_media_type', message: 'Directus returned disallowed content type' },
          {
            status: 415,
            headers: {
              'X-Content-Type-Options': 'nosniff',
              'Cache-Control': 'no-store',
            },
          },
        );
      }
      const errorStatus = response.status >= 400 && response.status < 600 ? response.status : 502;
      return Response.json(
        { error: 'cms_error', message: 'cms request failed' },
        {
          status: errorStatus,
          headers: {
            'X-Content-Type-Options': 'nosniff',
            'Cache-Control': 'no-store',
          },
        },
      );
    }

    const declaredLen = Number.parseInt(response.headers.get('content-length') || '', 10);
    if (Number.isFinite(declaredLen) && declaredLen > MAX_UPSTREAM_BYTES) {
      await response.body?.cancel().catch(() => {});
      return Response.json(
        { error: 'payload_too_large', message: 'upstream asset exceeds maximum allowed size' },
        { status: 413, headers: { 'Cache-Control': 'no-store' } },
      );
    }

    let body: BodyInit | null = null;
    if (method !== 'HEAD') {
      const bounded = await readBoundedBody(response, MAX_UPSTREAM_BYTES);
      if (bounded === null) {
        return Response.json(
          { error: 'payload_too_large', message: 'upstream asset exceeds maximum allowed size' },
          { status: 413, headers: { 'Cache-Control': 'no-store' } },
        );
      }
      body = bounded as unknown as BodyInit;
    } else {
      await response.body?.cancel().catch(() => {});
    }

    const responseHeaders: Record<string, string> = {
      'Content-Type': contentType,
      'X-Content-Type-Options': 'nosniff',
      'Cache-Control': response.ok
        ? 'public, s-maxage=60, stale-while-revalidate=300'
        : 'no-store',
    };
    if (safePath.startsWith('assets/')) {
      responseHeaders['Content-Security-Policy'] = "default-src 'none'; sandbox";
      const mimeLower = contentType.split(';')[0]?.trim().toLowerCase() ?? '';
      if (mimeLower === 'application/pdf' || mimeLower === 'application/octet-stream') {
        responseHeaders['Content-Disposition'] = 'attachment';
      }
    }

    return new Response(body, {
      status: response.status,
      headers: responseHeaders,
    });
  } catch {
    return Response.json(
      { error: 'cms_unavailable', message: 'cms request failed' },
      { status: 502, headers: { 'Cache-Control': 'no-store' } },
    );
  }
}

export async function GET(
  request: NextRequest,
  { params }: { params: Promise<{ path: string[] }> },
): Promise<Response> {
  const { path } = await params;
  return proxy(request, path ?? []);
}

export async function HEAD(
  request: NextRequest,
  { params }: { params: Promise<{ path: string[] }> },
): Promise<Response> {
  const { path } = await params;
  return proxy(request, path ?? []);
}
