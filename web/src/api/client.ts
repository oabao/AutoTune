/**
 * 轻量 API 客户端：REST fetch + SSE 事件订阅。
 * dev 下经 Vite 代理到 Go 后端，生产由 Gin 直接托管。
 * 所有请求自动携带 Authorization: Bearer <token>（来自 localStorage 凭证）。
 */

import type {
  AccessPlanResponse,
  AdapterFilter,
  AdapterInfo,
  AdmissionResult,
  AgentEvent,
  ArtifactInfo,
  AuditLog,
  BuildSpec,
  CandidateAdmissionRequest,
  CandidateVisibility,
  ComponentOpResult,
  CoreHygieneReport,
  CreateTaskRequest,
  DiscoveryReport,
  EvolutionBudgetPlan,
  EvolutionContract,
  EvolutionContractResponse,
  EvolutionPlanResponse,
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
  UpsertProgramRequest,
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

/**
 * 带原始响应体的 API 错误。
 *
 * 为什么需要它：`request()` 原本只把 `{error}` 或状态码抽成 message，其余字段全丢。
 * 但 P7a Core 卫生的 ERROR 分支是 **HTTP 500 且响应体里带完整报告**
 * （`errors[]` + 现扫明细 + violation_total），丢掉响应体只会让面板剩下
 * 「500 Internal Server Error」这种对排查毫无用处的信息。
 *
 * 保留 `status` 与解析后的 `body`，让调用方自己决定要不要用；
 * 因为它继承 Error，所有既有 `catch (e) as Error` 调用点行为不变。
 */
export class ApiError extends Error {
  /** HTTP 状态码。 */
  readonly status: number;
  /** 解析后的响应体（JSON 对象 / 原始文本）。 */
  readonly body: unknown;

  constructor(message: string, status: number, body: unknown) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.body = body;
  }
}

/** 构造 ApiError：抽 `{error}` 作 message，同时保留可解析的 JSON body。 */
async function responseError(res: Response): Promise<ApiError> {
  const text = await res.text().catch(() => '');
  const fallback = `HTTP ${res.status}${res.statusText ? ` ${res.statusText}` : ''}`;
  let body: unknown = text;
  let message = '';
  let isJson = false;
  try {
    const parsed: unknown = JSON.parse(text);
    body = parsed;
    isJson = true;
    if (parsed && typeof parsed === 'object') {
      const raw = (parsed as { error?: unknown }).error;
      if (typeof raw === 'string' && raw) message = raw;
    }
  } catch {
    // 非 JSON 响应：message 走下面的截断原文。
  }
  if (message) return new ApiError(message, res.status, body);

  // 关键：**有 JSON 但没有 `error` 字段**时不要把整段 JSON 当提示。
  // P7a 的 ERROR 分支返回的是一份报告对象（errors[] + 现扫明细），
  // 直接 JSON.stringify 进 Alert 会把几百 KB 的 body 铺满屏幕，
  // 真正的可读原因反而被淹没。这类响应的 message 用状态码兜底，
  // 结构化原因由调用方从 `body` 里取。
  const textMessage = isJson ? fallback : text.slice(0, 300).trim() || fallback;
  return new ApiError(textMessage, res.status, body);
}

/**
 * `request()` 的可选开关。
 *
 * 全局默认行为保持不变（非 2xx 一律抛错）。只有像 P7a Core 卫生这种
 * 「ERROR 也是判定结果、且响应体就是完整报告」的端点才显式 opt-in。
 */
export interface RequestOptions {
  /**
   * 允许把「响应体自述是判定报告」的**非 2xx 响应**当数据返回。
   *
   * 为什么必须这样接：后端 §5.3 约定 `status=ERROR` 回 HTTP 500，但 500 的 body
   * 是一份完整 `Report`（`status` / `errors[]` / 现扫明细）。如果照旧抛错，
   * `useQuery` 会进 `isError`、`data` 为 `undefined`，页面就永远走不到
   * `decideVerdict` 里「errors 非空 ⇒ 无法判定」那几条分支 —— 为「不能假通过」
   * 写的核心逻辑，恰好对最需要它的场景不可达。
   *
   * 判定条件收紧到 `typeof body.status === 'string'`：gin Recovery 的空体、
   * 路由未挂载的 404、`{"error":…}` 之类一律照旧抛错，不会被误当报告。
   */
  acceptErrorBody?: boolean;
}

async function authenticatedFetch(path: string, init?: RequestInit): Promise<Response> {
  const headers = new Headers(init?.headers);
  if (!headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const token = getToken();
  if (token) headers.set('Authorization', `Bearer ${token}`);

  const res = await fetch(`${BASE}${path}`, { ...init, headers });
  // 401 不参与 acceptErrorBody：登录失效必须仍走全局跳转。
  if (res.status === 401) {
    handleUnauthorized();
    throw await responseError(res);
  }
  return res;
}

async function request<T>(
  path: string,
  init?: RequestInit,
  opts?: RequestOptions,
): Promise<T> {
  const res = await authenticatedFetch(path, init);
  if (!res.ok) {
    if (opts?.acceptErrorBody) {
      const body = (await res.json().catch(() => null)) as { status?: unknown } | null;
      if (body && typeof body.status === 'string') return body as T;
      // 不是报告对象（空体 / 纯 error 体）⇒ 仍按失败处理，走下面的兜底文案。
      throw new ApiError(
        typeof (body as { error?: unknown } | null)?.error === 'string'
          ? ((body as { error: string }).error)
          : `HTTP ${res.status}${res.statusText ? ` ${res.statusText}` : ''}`,
        res.status,
        body,
      );
    }
    throw await responseError(res);
  }
  return res.json() as Promise<T>;
}

async function requestEvolutionContract(id: string, init?: RequestInit): Promise<EvolutionContractResponse> {
  const res = await authenticatedFetch(`/programs/${encodeURIComponent(id)}/evolution-contract`, init);
  if (!res.ok) throw await responseError(res);
  const body = await res.json() as Omit<EvolutionContractResponse, 'etag'>;
  if (typeof body?.declared !== 'boolean' || typeof body.contract?.declared !== 'boolean') {
    throw new Error('契约响应缺少声明状态');
  }
  return { ...body, etag: res.headers.get('ETag') };
}

function isAdmissionResult(body: unknown): body is AdmissionResult {
  const result = body as Partial<AdmissionResult> | null;
  return !!result && (result.verdict === 'PASS' || result.verdict === 'REJECTED' || result.verdict === 'INVALID')
    && typeof result.code === 'string' && typeof result.reason === 'string'
    && typeof result.effective_level === 'string' && typeof result.declared === 'boolean'
    && result.contract?.declared === result.declared;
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

/**
 * 无响应体的请求（DELETE / 204）：只校验状态码，不解析 JSON。
 */
async function requestVoid(path: string, init?: RequestInit): Promise<void> {
  const headers = new Headers(init?.headers);
  if (!headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const token = getToken();
  if (token) headers.set('Authorization', `Bearer ${token}`);

  const res = await fetch(`${BASE}${path}`, { ...init, headers });
  if (res.status === 401) {
    handleUnauthorized();
    throw await responseError(res);
  }
  if (!res.ok) {
    throw await responseError(res);
  }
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

  /** 单个程序详情（含 environments / build_spec），编辑抽屉回填用。 */
  getProgram: (id: string) => request<Program>(`/programs/${encodeURIComponent(id)}`),

  getEvolutionContract: (id: string) => requestEvolutionContract(id),

  updateEvolutionContract: (id: string, patch: Partial<EvolutionContract>, etag: string) =>
    requestEvolutionContract(id, {
      method: 'PUT',
      headers: { 'If-Match': etag },
      body: JSON.stringify(patch),
    }),

  checkCandidateAdmission: async (id: string, body: CandidateAdmissionRequest): Promise<AdmissionResult> => {
    const res = await authenticatedFetch(`/programs/${encodeURIComponent(id)}/candidate-admission`, {
      method: 'POST',
      body: JSON.stringify(body),
    });
    if (!res.ok) {
      const error = await responseError(res);
      if (res.status === 400 && isAdmissionResult(error.body) && error.body.verdict === 'INVALID') {
        return error.body;
      }
      throw error;
    }
    const result: unknown = await res.json();
    if (!isAdmissionResult(result) || result.verdict === 'INVALID') {
      throw new Error('候选准入响应缺少有效判定');
    }
    return result;
  },

  /** 新增程序（接入自有程序） */
  createProgram: (body: UpsertProgramRequest) =>
    request<Program>('/programs', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  /** 编辑程序 */
  updateProgram: (id: string, body: UpsertProgramRequest) =>
    request<Program>(`/programs/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(body),
    }),

  /** 删除程序（内置程序后端会拒绝） */
  deleteProgram: (id: string) =>
    requestVoid(`/programs/${encodeURIComponent(id)}`, { method: 'DELETE' }),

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

  /**
   * P7a Core 卫生守卫报告。
   *
   * 后端**无缓存**，每次请求现扫（实测 <100ms），所以这里也不加 staleTime：
   * 面板的唯一价值是「我刚改完，红没红」，缓存会让它说谎。
   *
   * `acceptErrorBody: true` 是必须的：`status=ERROR` 回 500 但 body 是完整报告，
   * 必须让它走正常渲染路径，否则「errors 非空 ⇒ 无法判定」的分支永远执行不到。
   */
  getCoreHygiene: () =>
    request<CoreHygieneReport>('/governance/core-hygiene', undefined, { acceptErrorBody: true }),

  listRoles: () => request<{ roles: RoleInfo[] }>('/roles'),

  listVersions: (programId: string) =>
    request<{ versions: ProgramVersionInfo[] }>(`/programs/${programId}/versions`),

  listKnowledge: (type?: string) =>
    request<{ items: KnowledgeItem[] }>(`/knowledge${type ? `?type=${encodeURIComponent(type)}` : ''}`),

  listWorkers: () => request<{ workers: WorkerInfo[] }>('/workers'),

  listQuotas: () => request<{ allocations: QuotaAllocation[] }>('/quotas'),

  listArtifacts: () => request<{ artifacts: ArtifactInfo[] }>('/artifacts'),

  /**
   * ① 接入阶段的 24 节点计划（只读，公网可访问）。
   *
   * 返回体里的 `wired` 是流程级接线状态，与节点级 `implemented` 相互独立，
   * 调用方必须分别展示，不能只看 implemented。
   */
  getAccessPlan: () => request<AccessPlanResponse>('/access/plan'),

  /** ①-B 程序进化的 6 个控制节点定义（只读，不含实现/接线状态）。 */
  getEvolutionPlan: () => request<EvolutionPlanResponse>('/evolution/plan'),

  /** ①-B 五级预算层级定义（只读，静态结构而非运行时进度）。 */
  getEvolutionBudgetPlan: () => request<EvolutionBudgetPlan>('/evolution/budget-plan'),
};

/** 端点探测结果：区分「后端没有这个路由」与「有路由但这次没取到」。 */
export type ProbeResult<T> =
  | { status: 'ok'; data: T }
  | { status: 'not-found' }
  | { status: 'error'; message: string };

/**
 * 探测一个只读端点是否真的存在（不抛异常）。
 *
 * 为什么不能直接用 `api.xxx`：`request()` 会把 404 与网络故障都收敛成
 * 一个 `Error('not found')`，而这两件事对运维的含义完全不同 ——
 *   · 404        → 后端压根没注册这个路由，是**能力缺失**（该如实写「未提供」）
 *   · 其它错误   → 服务在跑但这次请求失败，是**加载失败**（可重试）
 * 四阶段进度里 ③/④ 正处于「接口可能不存在」的状态，必须把两者分开显示，
 * 否则「没实现」会被误读成「临时故障」。
 */
export async function probeEndpoint<T>(path: string): Promise<ProbeResult<T>> {
  const headers = new Headers();
  const token = getToken();
  if (token) headers.set('Authorization', `Bearer ${token}`);

  try {
    const res = await fetch(`${BASE}${path}`, { method: 'GET', headers });
    if (res.status === 404) return { status: 'not-found' };
    if (res.status === 401) {
      handleUnauthorized();
      return { status: 'error', message: await errorMessage(res) };
    }
    if (!res.ok) return { status: 'error', message: await errorMessage(res) };
    return { status: 'ok', data: (await res.json()) as T };
  } catch (err) {
    return { status: 'error', message: (err as Error)?.message || '网络请求失败' };
  }
}

/**
 * 聚合事件流的握手信息（后端 `stream:"hello"` 帧）。
 *
 * `live` 里的任务能收到实时推送；`unavailable` 里的任务不在后端运行态
 * （已结束 / 进程重启），调用方应改走 `api.getTask()` 的历史事件补齐时间线。
 */
export interface TasksStreamInfo {
  /** 本次请求的任务列表（后端去重后，保持请求顺序）。 */
  tasks: string[];
  /** 成功建立实时订阅的任务。 */
  live: string[];
  /** 后端无运行态的任务，需要前端走历史回放。 */
  unavailable: string[];
  /** 服务端心跳间隔（秒），便于前端做超时判定。 */
  heartbeatSeconds: number;
}

/** 聚合流的可选回调（不传也能正常工作）。 */
export interface TasksStreamHandlers {
  /** 握手帧到达（连接建立成功）。 */
  onOpen?: (info: TasksStreamInfo) => void;
  /** 某任务的实时通道已关闭（任务结束）；其余任务不受影响。 */
  onTaskClosed?: (taskId: string) => void;
  /** 流自然结束（服务端关闭 / 网络断开）。 */
  onEnd?: () => void;
}

/**
 * 订阅单个任务的 Agent 事件流（SSE）。
 *
 * 使用 fetch + ReadableStream（可携带 Authorization），返回关闭函数（AbortController 断开）。
 * 保留此函数是为了向后兼容：任务详情页等单任务场景仍在用它。
 * 大屏多任务场景请用 {@link subscribeTasksEvents}（一条连接订阅多个任务）。
 */
export function subscribeTaskEvents(
  taskId: string,
  onEvent: (e: AgentEvent) => void,
  onError?: (err: unknown) => void,
): () => void {
  return openEventStream(
    `${BASE}/optimization/tasks/${taskId}/events`,
    (payload) => {
      const event = safeParseJSON(payload);
      if (event) onEvent(event as unknown as AgentEvent);
    },
    onError,
  );
}

/**
 * 订阅多个任务的 Agent 事件流（SSE 聚合端点）。
 *
 * 一条 HTTP 连接订阅整批任务，取代「N 个任务循环调用 subscribeTaskEvents → N 条连接」
 * 的旧做法（HTTP/1.1 同域并发上限 6，任务一多就会被浏览器排队）。
 *
 * 帧格式（后端 `/optimization/events/stream`）：
 *   - 控制帧：`{"stream":"hello"|"task-closed", ...}` → 交给 handlers，不当作事件；
 *   - 事件帧：`{"task_id":"xxx","seq":1,"role":"...",...}` → 回调 `onEvent(taskId, event)`。
 *
 * @param taskIds  要订阅的任务 ID 列表（空数组时直接返回空关闭函数，不发请求）。
 * @param onEvent  收到事件时回调，第一个参数是所属任务 ID。
 * @param onError  连接/解析错误回调（AbortError 已内部过滤）。
 * @param handlers 可选：握手、任务结束、流结束回调。
 * @returns 关闭函数（重复调用安全）。
 */
export function subscribeTasksEvents(
  taskIds: string[],
  onEvent: (taskId: string, e: AgentEvent) => void,
  onError?: (err: unknown) => void,
  handlers: TasksStreamHandlers = {},
): () => void {
  const ids = Array.from(new Set(taskIds.filter((id) => typeof id === 'string' && id.length > 0)));
  if (ids.length === 0) return () => undefined;

  const url = `${BASE}/optimization/events/stream?tasks=${encodeURIComponent(ids.join(','))}`;
  return openEventStream(
    url,
    (payload) => {
      const parsed = safeParseJSON(payload);
      if (!parsed) return;
      const record = parsed as Record<string, unknown>;

      // 控制帧：带 stream 字段
      const stream = record['stream'];
      if (typeof stream === 'string') {
        if (stream === 'hello') {
          handlers.onOpen?.({
            tasks: asStringArray(record['tasks']),
            live: asStringArray(record['live']),
            unavailable: asStringArray(record['unavailable']),
            heartbeatSeconds:
              typeof record['heartbeat_seconds'] === 'number' ? record['heartbeat_seconds'] : 15,
          });
        } else if (stream === 'task-closed') {
          const closedId = record['task_id'];
          if (typeof closedId === 'string' && closedId) handlers.onTaskClosed?.(closedId);
        }
        return;
      }

      // 事件帧：必须带 task_id（聚合端点独有字段），据此分流到对应任务
      const taskId = record['task_id'];
      if (typeof taskId !== 'string' || !taskId) return;
      onEvent(taskId, toAgentEvent(record));
    },
    onError,
    handlers.onEnd,
  );
}

/** 宽松地取字符串数组（缺字段 / 类型不符 → 空数组）。 */
function asStringArray(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  return value.filter((item): item is string => typeof item === 'string');
}

/** JSON 解析（失败返回 null，调用方静默忽略该帧）。 */
function safeParseJSON(payload: string): unknown | null {
  try {
    return JSON.parse(payload) as unknown;
  } catch {
    return null;
  }
}

/**
 * 把后端帧（扁平化的 AgentEvent + 额外字段）收敛成前端的 AgentEvent。
 *
 * 做显式字段搬运而不是直接 `as AgentEvent`：SSE 帧里的 `type` 可能超出联合类型
 * （后端允许自由字符串），直接断言会让下游 switch 走到未定义分支。
 */
function toAgentEvent(record: Record<string, unknown>): AgentEvent {
  const rawType = record['type'];
  const event: AgentEvent = {
    seq: typeof record['seq'] === 'number' ? record['seq'] : 0,
    role: typeof record['role'] === 'string' ? record['role'] : 'system',
    type: (typeof rawType === 'string' ? rawType : 'status') as AgentEvent['type'],
    message: typeof record['message'] === 'string' ? record['message'] : '',
    at: typeof record['at'] === 'string' ? record['at'] : '',
  };
  const stage = record['stage'];
  if (typeof stage === 'string' && stage) event.stage = stage;
  const round = record['round'];
  if (typeof round === 'number') event.round = round;
  const visibility = record['candidate_visibility'] as Partial<CandidateVisibility> | undefined;
  if (visibility && typeof visibility.candidate_id === 'string' && typeof visibility.count === 'number'
    && (visibility.stage === 'FILTERED' || visibility.stage === 'TRUNCATED')) {
    event.candidate_visibility = {
      candidate_id: visibility.candidate_id, stage: visibility.stage, count: visibility.count,
    };
  }
  return event;
}

/**
 * 打开一条 SSE 连接，把每个 `data:` 帧的原始 payload 交给 onPayload。
 *
 * 这是两个订阅函数（单任务 / 多任务）唯一的底层实现：鉴权头、401 处理、
 * 帧切分（`\n\n`）、AbortError 过滤都在这里做一次，避免两份容易走偏的副本。
 */
function openEventStream(
  url: string,
  onPayload: (payload: string) => void,
  onError?: (err: unknown) => void,
  onEnd?: () => void,
): () => void {
  const controller = new AbortController();
  const headers: Record<string, string> = { Accept: 'text/event-stream' };
  const token = getToken();
  if (token) headers['Authorization'] = `Bearer ${token}`;

  fetch(url, { method: 'GET', headers, signal: controller.signal })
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
            const payload = extractDataPayload(frame);
            if (payload !== null) onPayload(payload);
            idx = buffer.indexOf('\n\n');
          }
        }
        // 处理最后一个没有以空行结尾的帧（部分代理会丢掉末尾空行）
        const tail = extractDataPayload(buffer);
        if (tail !== null) onPayload(tail);
        onEnd?.();
      };
      pump().catch((err) => {
        if ((err as Error)?.name !== 'AbortError') {
          onError?.(err);
          onEnd?.();
        }
      });
    })
    .catch((err) => {
      if ((err as Error)?.name !== 'AbortError') {
        onError?.(err);
        onEnd?.();
      }
    });

  return () => controller.abort();
}

/**
 * 解析单个 SSE 帧：取以 "data:" 开头的行拼接后返回 payload；注释帧（": ping"）返回 null。
 */
function extractDataPayload(frame: string): string | null {
  const dataLines: string[] = [];
  for (const line of frame.split('\n')) {
    if (line.startsWith(':')) continue;
    if (line.startsWith('data:')) {
      dataLines.push(line.slice(5).replace(/^ /, ''));
    }
  }
  if (dataLines.length === 0) return null;
  return dataLines.join('\n');
}
