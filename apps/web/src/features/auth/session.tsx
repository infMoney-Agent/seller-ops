'use client';

import { createContext, useContext } from 'react';
import { clearAllBatchFetchStorage } from '@/features/research/batch-fetch-store';

export type Role = 'owner' | 'member';
export type SellerSession = {
  id: number;
  name: string;
  email: string;
  emailVerified?: boolean;
  workspaceId: number;
  role: Role | '';
};

const SellerSessionContext = createContext<SellerSession | null>(null);

export function SellerSessionProvider({
  session,
  children
}: {
  session: SellerSession;
  children: React.ReactNode;
}) {
  return <SellerSessionContext.Provider value={session}>{children}</SellerSessionContext.Provider>;
}

export function useSellerSession() {
  const session = useContext(SellerSessionContext);
  if (!session) throw new Error('Missing dashboard session');
  return session;
}

export function useSellerUser() {
  const session = useSellerSession();
  return { fullName: session.name, emailAddresses: [{ emailAddress: session.email }] };
}

const accountErrors: Record<string, string> = {
  'sign in required': '请先登录。',
  'session expired': '登录已过期，请重新登录。',
  'workspace access denied': '账号尚未绑定工作区，请联系管理员初始化。',
  'member not found': '未找到成员。',
  'invalid role': '无效的成员角色。',
  'workspace requires an owner': '工作区必须至少有一位所有者。',
  'invalid email': '邮箱地址无效。',
  'invitation not found': '未找到邀请。',
  'invitation unavailable': '此邀请已失效，或与当前登录邮箱不匹配。',
  'email verification required': '请先在账号服务完成邮箱验证，再接受邀请。',
  'account belongs to another company': '当前账号已绑定其他公司，无法接受此邀请。',
  'invalid request origin': '请求来源无效。',
  'invalid request': '请求参数无效。'
};

export async function request<T>(path: string, method = 'GET', body?: object): Promise<T> {
  const headers = new Headers(body ? { 'Content-Type': 'application/json' } : undefined);
  const response = await fetch(path, {
    method,
    cache: 'no-store',
    headers,
    ...(body ? { body: JSON.stringify(body) } : {})
  });
  if (!response.ok) {
    const data = await response.json().catch(() => null);
    throw new Error(accountErrors[data?.message] ?? `请求失败（${response.status}）`);
  }
  return response.status === 204 ? (undefined as T) : response.json();
}

export async function signOut() {
  clearAllBatchFetchStorage();
  await request('/api/auth/logout', 'POST');
  window.location.assign('/auth/sign-in');
}
