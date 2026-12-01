import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import { useNavigate } from 'react-router-dom';
import { api, setUnauthorizedHandler } from '../api/client';
import type { AuthUser } from '../api/types';
import { clearAuth, loadAuth, saveAuth } from './auth';

interface AuthContextValue {
  user: AuthUser | null;
  login: (username: string, password: string) => Promise<void>;
  logout: () => void;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<AuthUser | null>(() => loadAuth()?.user ?? null);
  const navigate = useNavigate();

  const logout = useCallback(() => {
    clearAuth();
    setUser(null);
    navigate('/login', { replace: true });
  }, [navigate]);

  // 注册全局 401 处理：清凭证 + 跳登录（保留回跳地址）。登录请求本身不触发该处理。
  useEffect(() => {
    setUnauthorizedHandler(() => {
      clearAuth();
      setUser(null);
      const from = window.location.pathname + window.location.search;
      navigate(`/login?from=${encodeURIComponent(from)}`, { replace: true });
    });
    return () => setUnauthorizedHandler(() => {});
  }, [navigate]);

  const login = useCallback(async (username: string, password: string) => {
    const res = await api.login(username, password);
    saveAuth({ token: res.token, user: res.user });
    setUser(res.user);
  }, []);

  const value = useMemo<AuthContextValue>(
    () => ({ user, login, logout }),
    [user, login, logout],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error('useAuth 必须在 AuthProvider 内使用');
  }
  return ctx;
}
