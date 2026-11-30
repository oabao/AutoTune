/**
 * 轻量 API 客户端：REST fetch + SSE 事件订阅。
 * dev 下经 Vite 代理到 Go 后端，生产由 Gin 直接托管。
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
  KnowledgeItem,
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

const BASE = '/api/v1';

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${BASE}${path}`, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      // MVP 单用户：默认以组织管理员身份访问（§8.5 模型调用权限，生产接登录/OIDC）。
      'X-User-ID': 'usr-demo-admin',
      'X-User-Role': 'organization_admin',
      ...(init?.headers ?? {}),
    },
  });
  if (!res.ok) {
    const body = await res.text().catch(() => '');
    throw new Error(body || `${res.status} ${res.statusText}`);
  }
  return res.json() as Promise<T>;
}

export const api = {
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

  createUser: (body: { name: string; email?: string; org_id?: string; role?: string }) =>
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
    const res = await fetch(`${BASE}/adapters/upload`, {
      method: 'POST',
      headers: {
        'X-User-ID': 'usr-demo-admin',
        'X-User-Role': 'organization_admin',
      },
      body: form,
    });
    if (!res.ok) {
      const body = await res.text().catch(() => '');
      throw new Error(body || `${res.status} ${res.statusText}`);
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
 * 返回关闭函数，组件卸载时调用以断开连接。
 */
export function subscribeTaskEvents(
  taskId: string,
  onEvent: (e: AgentEvent) => void,
  onError?: (err: Event) => void,
): () => void {
  const es = new EventSource(`${BASE}/optimization/tasks/${taskId}/events`);
  es.onmessage = (ev) => {
    try {
      onEvent(JSON.parse(ev.data) as AgentEvent);
    } catch {
      // 忽略无法解析的帧
    }
  };
  es.onerror = (err) => {
    onError?.(err);
  };
  return () => es.close();
}
