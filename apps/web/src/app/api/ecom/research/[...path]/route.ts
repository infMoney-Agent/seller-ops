import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { isAllowedAppOrigin } from '@/lib/backend';
import { serverTiming } from '@/lib/http-performance';
import { resolveWorkspaceSession } from '@/lib/workspace-session';
import {
  dispatchResearchRPC,
  researchTimeoutMs,
  researchConnectFailure,
  signResearchHeaders
} from '@/features/research/research-connect';

export const runtime = 'nodejs';

const TEMPLATE_FILES = new Set([
  'product_profile.csv',
  'product_monthly.csv',
  'keyword_monthly.csv'
]);

async function handle(request: Request, { params }: { params: Promise<{ path: string[] }> }) {
  const started = performance.now();
  const path = (await params).path.join('/');
  if (request.method === 'GET' && path.startsWith('templates/')) {
    const fileName = path.slice('templates/'.length);
    if (TEMPLATE_FILES.has(fileName)) {
      const content = await readFile(
        join(process.cwd(), 'public', 'templates', 'research', fileName)
      );
      return new Response(content, {
        status: 200,
        headers: {
          'Content-Type': 'text/csv; charset=utf-8',
          'Content-Disposition': `attachment; filename="${fileName}"`,
          'Cache-Control': 'public, max-age=3600'
        }
      });
    }
  }
  const url = new URL(request.url);
  const write = !['GET', 'HEAD'].includes(request.method);
  if (write && !isAllowedAppOrigin(request)) {
    return Response.json(
      { reason: 'FORBIDDEN_ORIGIN', message: '请求来源无效。' },
      { status: 403 }
    );
  }
  const secret = process.env.SCREENING_INTERNAL_SECRET || '';
  if (secret.length < 32) {
    return Response.json(
      { reason: 'SERVICE_UNCONFIGURED', message: '商品调研服务尚未配置。' },
      { status: 503 }
    );
  }

  let oversized = false;
  try {
    const authOutcome = await resolveWorkspaceSession(request);
    if (!authOutcome.ok) {
      if (authOutcome.reason === 'unauthenticated') {
        return Response.json({ reason: 'UNAUTHENTICATED', message: '请先登录。' }, { status: 401 });
      }
      if (authOutcome.reason === 'no_workspace') {
        return Response.json(
          { reason: 'NO_WORKSPACE', message: '账号尚未绑定租户，请联系管理员。' },
          { status: 403 }
        );
      }
      if (authOutcome.reason === 'workspace_switched') {
        return Response.json(
          { reason: 'WORKSPACE_SWITCHED', message: '工作区已切换，请刷新页面。' },
          { status: 409 }
        );
      }
      return Response.json(
        { reason: 'AUTH_UNAVAILABLE', message: '身份服务暂不可用。' },
        { status: 502 }
      );
    }
    const { session, durationMs: authDuration } = authOutcome;

    // Multipart upload for import preview
    if (request.method === 'POST' && path === 'imports/preview') {
      const targetPath = '/api/v1/research/imports/preview' + url.search;
      const signed = signResearchHeaders('POST', targetPath, session, secret);
      const headers = new Headers(signed);
      const contentType = request.headers.get('content-type');
      if (contentType) headers.set('content-type', contentType);
      const limit = 15 * 1024 * 1024 + 64 * 1024;
      if (Number(request.headers.get('content-length') || 0) > limit) {
        return Response.json(
          { reason: 'IMPORT_FILE_TOO_LARGE', message: '上传文件过大（上限 15MB）。' },
          { status: 413 }
        );
      }
      let length = 0;
      const body = request.body?.pipeThrough(
        new TransformStream<Uint8Array, Uint8Array>({
          transform(chunk, controller) {
            length += chunk.byteLength;
            if (length > limit) {
              oversized = true;
              throw new Error('Payload too large');
            }
            controller.enqueue(chunk);
          }
        })
      );
      const apiStarted = performance.now();
      const init: RequestInit & { duplex?: string } = {
        method: 'POST',
        headers,
        body,
        duplex: 'half',
        cache: 'no-store',
        redirect: 'error',
        signal: AbortSignal.timeout(180000)
      };
      const upstream = await fetch(
        new URL(targetPath, process.env.SCREENING_API_URL || 'http://127.0.0.1:18090'),
        init
      );
      const responseHeaders = new Headers({
        'Cache-Control': 'no-store',
        'Server-Timing': serverTiming(
          authDuration,
          performance.now() - apiStarted,
          performance.now() - started
        )
      });
      const ct = upstream.headers.get('content-type');
      if (ct) responseHeaders.set('content-type', ct);
      return new Response(upstream.body, { status: upstream.status, headers: responseHeaders });
    }

    // Connect RPC dispatch
    const apiStarted = performance.now();
    const responseHeaders = () => ({
      'Cache-Control': 'no-store',
      'Server-Timing': serverTiming(
        authDuration,
        performance.now() - apiStarted,
        performance.now() - started
      )
    });
    try {
      const result = await dispatchResearchRPC(
        request,
        url,
        path,
        session,
        secret,
        write
          ? AbortSignal.timeout(researchTimeoutMs(request.method, path))
          : AbortSignal.any([request.signal, AbortSignal.timeout(120000)])
      );
      if (!result) {
        return Response.json(
          { reason: 'NOT_FOUND', message: '商品调研接口不存在。' },
          { status: 404, headers: responseHeaders() }
        );
      }
      return Response.json(result.body, { status: result.status, headers: responseHeaders() });
    } catch (error) {
      const failure = researchConnectFailure(error);
      return Response.json(failure.body, { status: failure.status, headers: responseHeaders() });
    }
  } catch (error) {
    console.error(
      'Research proxy failed',
      error instanceof Error ? error.message : 'Unknown error'
    );
    return Response.json(
      {
        reason: oversized ? 'IMPORT_FILE_TOO_LARGE' : 'BACKEND_UNAVAILABLE',
        message: oversized ? '上传文件过大（上限 15MB）。' : '商品调研服务暂时不可用。'
      },
      { status: oversized ? 413 : 502 }
    );
  }
}

export const GET = handle;
export const POST = handle;
export const PUT = handle;
export const PATCH = handle;
export const DELETE = handle;
