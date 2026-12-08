import 'server-only';
import { randomBytes } from 'node:crypto';
import {
  Code,
  ConnectError,
  createClient,
  type Client,
  type Interceptor,
  type Transport
} from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-node';
import type { DescService } from '@bufbuild/protobuf';

const HEADER_TRACE_ID = 'x-trace-id';
const HEADER_CALLER = 'x-rpc-caller';
const DEFAULT_CALLER = 'web-bff';

const transports = new Map<string, Transport>();

function roundMs(ms: number): number {
  return Math.round(ms * 100) / 100;
}

function writeRPCLog(level: 'info' | 'error', payload: Record<string, unknown>) {
  const line =
    JSON.stringify({
      time: new Date().toISOString(),
      level: level.toUpperCase(),
      msg: 'rpc_request',
      ...payload
    }) + '\n';
  if (level === 'error') {
    process.stderr.write(line);
  } else {
    process.stdout.write(line);
  }
}

const rpcTraceInterceptor: Interceptor = (next) => async (req) => {
  const start = performance.now();
  const traceId = req.header.get(HEADER_TRACE_ID)?.trim() || randomBytes(16).toString('hex');
  const caller = req.header.get(HEADER_CALLER)?.trim() || DEFAULT_CALLER;
  req.header.set(HEADER_TRACE_ID, traceId);
  req.header.set(HEADER_CALLER, caller);

  const userId = req.header.get('x-screening-user') || req.header.get('x-seller-user') || undefined;
  const workspaceId = req.header.get('x-screening-workspace') || undefined;
  const procedure = `/${req.service.typeName}/${req.method.name}`;

  try {
    const res = await next(req);
    writeRPCLog('info', {
      event: 'rpc.client',
      trace_id: traceId,
      caller,
      procedure,
      ...(userId ? { user_id: userId } : {}),
      ...(workspaceId ? { workspace_id: workspaceId } : {}),
      duration_ms: roundMs(performance.now() - start),
      code: 'ok'
    });
    return res;
  } catch (err) {
    const code =
      err instanceof ConnectError ? (Code[err.code] || String(err.code)).toLowerCase() : 'unknown';
    const message =
      err instanceof ConnectError
        ? err.rawMessage || err.message
        : err instanceof Error
          ? err.message
          : String(err);
    writeRPCLog('error', {
      event: 'rpc.client',
      trace_id: traceId,
      caller,
      procedure,
      ...(userId ? { user_id: userId } : {}),
      ...(workspaceId ? { workspace_id: workspaceId } : {}),
      duration_ms: roundMs(performance.now() - start),
      code,
      error: message
    });
    throw err;
  }
};

export function getInternalConnectTransport(baseUrl: string, defaultTimeoutMs: number): Transport {
  const key = `${baseUrl}|${defaultTimeoutMs}`;
  let transport = transports.get(key);
  if (!transport) {
    transport = createConnectTransport({
      baseUrl,
      httpVersion: '1.1',
      useBinaryFormat: true,
      defaultTimeoutMs,
      interceptors: [rpcTraceInterceptor]
    });
    transports.set(key, transport);
  }
  return transport;
}

export function getInternalConnectClient<T extends DescService>(
  service: T,
  baseUrl: string,
  defaultTimeoutMs: number
): Client<T> {
  return createClient(service, getInternalConnectTransport(baseUrl, defaultTimeoutMs));
}
