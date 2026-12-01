/**
 * 前端凭证持久化：localStorage 键 `rsi.auth`，存 `{ token, user }`。
 * user 直接来自登录响应，前端不做 token 解码。
 */
import type { AuthUser } from '../api/types';

const STORAGE_KEY = 'rsi.auth';

export interface AuthState {
  token: string;
  user: AuthUser;
}

export function loadAuth(): AuthState | null {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as AuthState;
    if (!parsed?.token || !parsed?.user?.id) return null;
    return parsed;
  } catch {
    return null;
  }
}

export function saveAuth(state: AuthState): void {
  localStorage.setItem(STORAGE_KEY, JSON.stringify(state));
}

export function clearAuth(): void {
  localStorage.removeItem(STORAGE_KEY);
}

export function getToken(): string | null {
  return loadAuth()?.token ?? null;
}
