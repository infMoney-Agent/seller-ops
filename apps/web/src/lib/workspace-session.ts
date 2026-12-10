import 'server-only';
import { createHash } from 'node:crypto';
import { authBackendResponse } from '@/lib/auth-backend';
import type { SellerSession } from '@/features/auth/session';

export type WorkspaceSessionOutcome =
  | { ok: true; session: SellerSession; durationMs: number }
  | {
      ok: false;
      reason: 'unauthenticated' | 'upstream_error' | 'no_workspace' | 'workspace_switched';
      durationMs: number;
    };

const SESSION_CACHE_TTL_MS = 5_000;
const SESSION_CACHE_MAX_ENTRIES = 512;

type CachedSession = {
  session: SellerSession;
  expiresAt: number;
};

type FetchSessionResult =
  | { ok: true; session: SellerSession }
  | { ok: false; reason: 'unauthenticated' | 'upstream_error' | 'no_workspace' };

const sessionCache = new Map<string, CachedSession>();
const inFlightSessions = new Map<string, Promise<FetchSessionResult>>();

function hashCookie(cookie: string): string {
  return createHash('sha256').update(cookie).digest('base64url');
}

export function invalidateWorkspaceSessionCache(cookie?: string | null): void {
  if (!cookie) {
    sessionCache.clear();
    return;
  }
  sessionCache.delete(hashCookie(cookie));
}

function readCachedSession(key: string): SellerSession | null {
  const entry = sessionCache.get(key);
  if (!entry) return null;
  if (Date.now() >= entry.expiresAt) {
    sessionCache.delete(key);
    return null;
  }
  return entry.session;
}

function writeCachedSession(key: string, session: SellerSession): void {
  if (sessionCache.size >= SESSION_CACHE_MAX_ENTRIES) {
    const oldestKey = sessionCache.keys().next().value;
    if (oldestKey !== undefined) sessionCache.delete(oldestKey);
  }
  sessionCache.set(key, {
    session,
    expiresAt: Date.now() + SESSION_CACHE_TTL_MS
  });
}

async function fetchAuthSession(cookie: string): Promise<FetchSessionResult> {
  const auth = await authBackendResponse('/api/auth/session', {
    headers: { cookie },
    cache: 'no-store',
    redirect: 'manual',
    signal: AbortSignal.timeout(10000)
  });
  if (auth.status === 401) {
    return { ok: false, reason: 'unauthenticated' };
  }
  if (!auth.ok) {
    return { ok: false, reason: 'upstream_error' };
  }
  const session: SellerSession = await auth.json();
  if (!Number.isSafeInteger(session.id) || session.id <= 0) {
    throw new Error('Invalid session');
  }
  if (
    !Number.isSafeInteger(session.workspaceId) ||
    session.workspaceId <= 0 ||
    !['owner', 'member'].includes(session.role)
  ) {
    return { ok: false, reason: 'no_workspace' };
  }
  return { ok: true, session };
}

function checkWorkspaceHeader(
  request: Request,
  session: SellerSession,
  durationMs: number
): WorkspaceSessionOutcome {
  if (
    request.headers.has('x-seller-workspace') &&
    request.headers.get('x-seller-workspace') !== String(session.workspaceId)
  ) {
    return { ok: false, reason: 'workspace_switched', durationMs };
  }
  return { ok: true, session, durationMs };
}

export async function resolveWorkspaceSession(request: Request): Promise<WorkspaceSessionOutcome> {
  const started = performance.now();
  const cookie = request.headers.get('cookie') || '';
  if (!cookie) {
    const result = await fetchAuthSession('');
    const durationMs = performance.now() - started;
    if (!result.ok) return { ...result, durationMs };
    return checkWorkspaceHeader(request, result.session, durationMs);
  }

  const key = hashCookie(cookie);
  const cached = readCachedSession(key);
  if (cached) {
    return checkWorkspaceHeader(request, cached, performance.now() - started);
  }

  let pending = inFlightSessions.get(key);
  if (!pending) {
    pending = fetchAuthSession(cookie)
      .then((result) => {
        if (result.ok) {
          writeCachedSession(key, result.session);
        }
        return result;
      })
      .finally(() => {
        inFlightSessions.delete(key);
      });
    inFlightSessions.set(key, pending);
  }

  const result = await pending;
  const durationMs = performance.now() - started;
  if (!result.ok) {
    return { ...result, durationMs };
  }
  return checkWorkspaceHeader(request, result.session, durationMs);
}
