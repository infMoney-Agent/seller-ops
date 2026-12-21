import { ExtensionBridgeError } from '../../lib/extension-bridge';
import type { BatchFetchTaskRecord } from './batch-fetch-store';

export function monthlyFailureKind(error: unknown) {
  const code = error instanceof ExtensionBridgeError ? error.code : undefined;
  const message = error instanceof Error ? error.message : String(error);
  switch (code) {
    case 'LOGIN_REQUIRED':
      return 'login';
    case 'CAPTCHA_REQUIRED':
      return 'captcha';
    case 'PERMISSION_REQUIRED':
      return 'permission';
    case 'RATE_LIMITED':
      return 'rate';
    case 'NETWORK_ERROR':
    case 'TIMEOUT':
      return 'network';
    case 'MONTHLY_ITEM_INVALID':
      return 'item';
    case 'MONTHLY_RESPONSE_INVALID':
      return 'response';
  }
  // Older extensions append generic login advice to every parse error.
  if (/未登录|请先登录|登录已过期|登录失效/.test(message)) return 'login';
  if (/月度数据为空|ASIN 不一致|ASIN 与当前商品|月份无效|接口指标|父体响应站点/.test(message))
    return 'item';
  if (code === 'PARSE_FAILED' || /接口未成功返回数据|响应结构无效/.test(message)) return 'legacy';
  return 'other';
}

export function createMonthlyStreak() {
  let previous = '';
  const asins = new Set<string>();
  return (asin: string, kind: ReturnType<typeof monthlyFailureKind> | 'success') => {
    if (previous !== kind) asins.clear();
    previous = kind;
    if (kind !== 'network' && kind !== 'response' && kind !== 'legacy') return false;
    asins.add(asin);
    return asins.size >= 3;
  };
}

export async function fetchWithMonthlyRetry<T>(
  fetchOnce: () => Promise<T>,
  wait: (ms: number) => Promise<void>,
  stopped: () => boolean
): Promise<T | undefined> {
  const delays = [2000, 5000];
  for (let attempt = 0; !stopped(); attempt++) {
    try {
      return await fetchOnce();
    } catch (error) {
      if (monthlyFailureKind(error) !== 'network' || attempt >= delays.length) throw error;
      if (!stopped()) await wait(delays[attempt]);
    }
  }
}

export function skipPausedMonthly(task: BatchFetchTaskRecord, asin: string): BatchFetchTaskRecord {
  const item = task.items[task.cursor];
  if (
    task.status !== 'paused' ||
    task.skippableMonthlyAsin !== asin ||
    item?.asin !== asin ||
    item.monthly.status !== 'pending'
  )
    return task;
  const now = Date.now();
  return {
    ...task,
    skippableMonthlyAsin: undefined,
    items: task.items.map((entry, index) =>
      index === task.cursor
        ? {
            ...entry,
            monthly: {
              status: 'failed' as const,
              dataRows: 0,
              error: '已手动跳过，可单独重试',
              updatedAt: now
            }
          }
        : entry
    )
  };
}
