/**
 * 轻量 API 客户端：REST fetch + SSE 事件订阅。
 * dev 下经 Vite 代理到 Go 后端，生产由 Gin 直接托管。
 * 所有请求自动携带 Authorization: Bearer <token>（来自 localStorage 凭证）。
 */

import type {
  AdapterFilter,
  AdapterInfo,
  AgentEvent,
  ArtifactInfo,
  AuditLog,
  BuildSpec,
  ComponentOpResult,
  CreateTaskRequest,
  DiscoveryReport,
  FinalCandidate,
  KnowledgeItem,
  LoginResponse,
  Membership,
  MetaIterationResult,
  ModelRoleInfo,
  OptimizationTask,
  Organization,
  Program,
  ProgramVersionInfo,
  QuotaAllocation,
  RegisterAdapterRequest,
  RoleInfo,
  StrategyInfo,
  UploadResult,
  User,
  WorkerInfo,
} from './types';
import { getToken } from '../auth/auth';

const BASE = '/api/v1';

let unauthorizedHandler: (() => void) | null = null;

/**
 * 注册全局 401 处理（由 AuthProvider 调用：清凭证 + 跳登录）。
 */
export function setUnauthorizedHandler(fn: () => void): void {
  unauthorizedHandler = fn;
}

function handleUnauthorized(): void {
  unauthorizedHandler?.();
}

/** 解析后端统一错误体 `{"error":"..."}`，回退到 HTTP 状态文案。 */
async function errorMessage(res: Response): Promise<string> {
  const body = await res.text().catch(() => '');
  try {
    const parsed = JSON.parse(body) as { error?: string };
    if (parsed?.error) return parsed.error;
  } catch {
    // 非 JSON 响应，使用原始文本。
  }
  return body || `${res.status} ${res.statusText}`;
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  if (!headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const token = getToken();
  if (token) headers.set('Authorization', `Bearer ${token}`);

  const res = await fetch(`${BASE}${path}`, { ...init, headers });
  if (res.status === 401) {
    handleUnauthorized();
    throw new Error(await errorMessage(res));
  }
  if (!res.ok) {
    throw new Error(await errorMessage(res));
  }
  return res.json() as Promise<T>;
}

/**
 * 下载类请求：携带 Authorization（浏览器发起的 <a href> 无法带 token）。
 * 从 Content-Disposition 解析附件名，回退到 fallbackName。
 */
async function requestFile(path: string, fallbackName = 'download.bin'): Promise<File> {
  const headers = new Headers();
  const token = getToken();
  if (token) headers.set('Authorization', `Bearer ${token}`);

  const res = await fetch(`${BASE}${path}`, { method: 'GET', headers });
  if (res.status === 401) {
    handleUnauthorized();
    throw new Error(await errorMessage(res));
  }
  if (!res.ok) {
    throw new Error(await errorMessage(res));
  }
  const blob = await res.blob();
  return new File([blob], filenameFrom(res.headers.get('Content-Disposition'), fallbackName), {
    type: res.headers.get('Content-Type') ?? blob.type,
  });
}

/** 从 Content-Disposition 解析 filename（支持 RFC 5987 的 filename*）。 */
function filenameFrom(disposition: string | null, fallback: string): string {
  if (!disposition) return fallback;
  const star = /filename\*=(?:UTF-8|utf-8)''([^;]+)/.exec(disposition);
  if (star?.[1]) {
    try {
      return decodeURIComponent(star[1].replace(/^"|"$/g, ''));
    } catch {
      // 解码失败时回退到普通 filename。
    }
  }
  const plain = /filename="?([^";]+)"?/i.exec(disposition);
  return plain?.[1]?.trim() || fallback;
}

/** 触发浏览器保存文件（Blob → 临时 URL → a.click）。 */
export function saveFile(file: File): void {
  const url = URL.createObjectURL(file);
  const a = document.createElement('a');
  a.href = url;
  a.download = file.name;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  // 延后释放，避免部分浏览器下载被中断。
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export const api = {
  /** 登录（独立请求，不触发全局 401 跳转，避免登录失败死循环）。 */
  login: async (username: string, password: string): Promise<LoginResponse> => {
    const res = await fetch(`${BASE}/auth/login`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username, password }),
    });
    if (!res.ok) {
      throw new Error(await errorMessage(res));
    }
    return res.json() as Promise<LoginResponse>;
  },

  getConfig: () => request<{ llm_mode: string; roles: ModelRoleInfo[] }>('/config'),

  listModelProfiles: () => request<{ profiles: ModelRoleInfo[] }>('/model-profiles'),

  updateModelProfile: (role: string, body: Record<string, unknown>) =>
    request<{ status: string }>(`/model-profiles/${role}`, {
      method: 'PUT',
      body: JSON.stringify(body),
    }),

  listPrograms: () => request<{ programs: Program[] }>('/programs'),

  getDiscovery: (programId: string) =>
    request<DiscoveryReport>(`/programs/${programId}/discovery-report`),

  getBuildSpec: (programId: string) =>
    request<{ program_id: string; build_spec: BuildSpec | null }>(`/programs/${programId}/build-spec`),

  updateBuildSpec: (programId: string, spec: BuildSpec) =>
    request<{ status: string }>(`/programs/${programId}/build-spec`, {
      method: 'PUT',
      body: JSON.stringify(spec),
    }),

  invokeComponentOp: (programId: string, op: string, config?: Record<string, unknown>) =>
    request<ComponentOpResult>(`/programs/${programId}/component/${op}`, {
      method: 'POST',
      body: JSON.stringify({ config }),
    }),

  listTasks: () => request<{ tasks: OptimizationTask[] }>('/optimization/tasks'),

  createTask: (body: CreateTaskRequest) =>
    request<{ task_id: string }>('/optimization/tasks', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  getTask: (taskId: string) => request<OptimizationTask>(`/optimization/tasks/${taskId}`),

  cancelTask: (taskId: string) =>
    request<{ status: string }>(`/optimization/tasks/${taskId}/cancel`, { method: 'POST' }),

  /** 最终方案：采纳候选的完整配置 + 元数据（用于顶部「最终方案」卡片）。 */
  getFinalCandidate: (taskId: string) =>
    request<FinalCandidate>(`/tasks/${encodeURIComponent(taskId)}/final-config`),

  /** 最终方案：下载 config.json（仅配置本体，可直接应用）。 */
  downloadFinalConfig: (taskId: string) =>
    requestFile(`/tasks/${encodeURIComponent(taskId)}/final-config?raw=1`),

  /** 最终方案：下载源码 patch（.patch）。无 patch 时抛出后端错误文案。 */
  downloadFinalPatch: (taskId: string) =>
    requestFile(`/tasks/${encodeURIComponent(taskId)}/final-patch`),

  runMetaOptimize: () => request<MetaIterationResult>('/meta/optimize', { method: 'POST' }),

  listStrategies: () => request<{ strategies: StrategyInfo[] }>('/meta/strategies'),

  promoteStrategy: (id: string) =>
    request<{ status: string; id: string; version: number }>(`/meta/strategies/${id}/promote`, {
      method: 'POST',
    }),

  listOrganizations: () => request<{ organizations: Organization[] }>('/organizations'),

  createOrganization: (name: string) =>
    request<Organization>('/organizations', {
      method: 'POST',
      body: JSON.stringify({ name }),
    }),

  listUsers: () => request<{ users: User[] }>('/users'),

  createUser: (body: { name: string; email?: string; org_id?: string; role?: string; password?: string }) =>
    request<User>('/users', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  listMemberships: (orgId: string) =>
    request<{ memberships: Membership[] }>(`/memberships?org_id=${encodeURIComponent(orgId)}`),

  listAdapters: (filter?: AdapterFilter) => {
    const params = new URLSearchParams();
    if (filter?.type) params.set('type', filter.type);
    if (filter?.language) params.set('language', filter.language);
    if (filter?.status) params.set('status', filter.status);
    const qs = params.toString();
    return request<{ adapters: AdapterInfo[] }>(`/adapters${qs ? `?${qs}` : ''}`);
  },

  getAdapter: (id: string) =>
    request<AdapterInfo>(`/adapters/${encodeURIComponent(id)}`),

  enableAdapter: (id: string) =>
    request<{ adapter_id: string; status: string }>(`/adapters/${encodeURIComponent(id)}/enable`, {
      method: 'POST',
    }),

  disableAdapter: (id: string) =>
    request<{ adapter_id: string; status: string }>(`/adapters/${encodeURIComponent(id)}/disable`, {
      method: 'POST',
    }),

  registerAdapter: (body: RegisterAdapterRequest) =>
    request<{ adapter_id: string; status: string; error_reason?: string }>('/adapters', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  uploadAdapterArtifact: async (file: File): Promise<UploadResult> => {
    const form = new FormData();
    form.append('file', file);
    const headers = new Headers();
    const token = getToken();
    if (token) headers.set('Authorization', `Bearer ${token}`);

    const res = await fetch(`${BASE}/adapters/upload`, {
      method: 'POST',
      headers,
      body: form,
    });
    if (res.status === 401) {
      handleUnauthorized();
      throw new Error(await errorMessage(res));
    }
    if (!res.ok) {
      throw new Error(await errorMessage(res));
    }
    return res.json() as Promise<UploadResult>;
  },

  listAuditLogs: (limit = 200) =>
    request<{ logs: AuditLog[] }>(`/audit-logs?limit=${limit}`),

  listRoles: () => request<{ roles: RoleInfo[] }>('/roles'),

  listVersions: (programId: string) =>
    request<{ versions: ProgramVersionInfo[] }>(`/programs/${programId}/versions`),

  listKnowledge: (type?: string) =>
    request<{ items: KnowledgeItem[] }>(`/knowledge${type ? `?type=${encodeURIComponent(type)}` : ''}`),

  listWorkers: () => request<{ workers: WorkerInfo[] }>('/workers'),

  listQuotas: () => request<{ allocations: QuotaAllocation[] }>('/quotas'),

  listArtifacts: () => request<{ artifacts: ArtifactInfo[] }>('/artifacts'),
};

/**
 * 订阅某任务的 Agent 事件流（SSE）。
 * 使用 fetch + ReadableStream（可携带 Authorization），返回关闭函数（AbortController 断开）。
 */
export function subscribeTaskEvents(
  taskId: string,
  onEvent: (e: AgentEvent) => void,
  onError?: (err: unknown) => void,
): () => void {
  const controller = new AbortController();
  const headers: Record<string, string> = { Accept: 'text/event-stream' };
  const token = getToken();
  if (token) headers['Authorization'] = `Bearer ${token}`;

  fetch(`${BASE}/optimization/tasks/${taskId}/events`, {
    method: 'GET',
    headers,
    signal: controller.signal,
  })
    .then((res) => {
      if (!res.ok) {
        if (res.status === 401) {
          handleUnauthorized();
        }
        void errorMessage(res).then((msg) => onError?.(new Error(msg)));
        return;
      }
      if (!res.body) {
        onError?.(new Error('响应无流'));
        return;
      }
      const reader = res.body.getReader();
      const decoder = new TextDecoder();
      let buffer = '';

      const pump = async (): Promise<void> => {
        for (;;) {
          const { done, value } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          let idx = buffer.indexOf('\n\n');
          while (idx >= 0) {
            const frame = buffer.slice(0, idx);
            buffer = buffer.slice(idx + 2);
            parseSSEFrame(frame, onEvent);
            idx = buffer.indexOf('\n\n');
          }
        }
      };
      pump().catch((err) => {
        if ((err as Error)?.name !== 'AbortError') onError?.(err);
      });
    })
    .catch((err) => {
      if ((err as Error)?.name !== 'AbortError') onError?.(err);
    });

  return () => controller.abort();
}

/**
 * 解析单个 SSE 帧：取以 "data:" 开头的行拼接后 JSON.parse；忽略 ": ping" 注释帧。
 */
function parseSSEFrame(frame: string, onEvent: (e: AgentEvent) => void): void {
  const dataLines: string[] = [];
  for (const line of frame.split('\n')) {
    if (line.startsWith(':')) continue;
    if (line.startsWith('data:')) {
      dataLines.push(line.slice(5).replace(/^ /, ''));
    }
  }
  if (dataLines.length === 0) return;
  try {
    onEvent(JSON.parse(dataLines.join('\n')) as AgentEvent);
  } catch {
    // 忽略无法解析的帧
  }
}
