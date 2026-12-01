import { useMemo } from 'react';
import {
  Alert,
  Button,
  Col,
  Collapse,
  Divider,
  Drawer,
  Form,
  Input,
  InputNumber,
  Radio,
  Row,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
  message,
} from 'antd';
import type { FormInstance } from 'antd';
import { MinusCircleOutlined, PlusOutlined } from '@ant-design/icons';
import type {
  AdapterInfo,
  BuildSpec,
  EnvironmentKind,
  EnvironmentNetwork,
  LoadCase,
  LoadDimension,
  LoadEvalMethod,
  LoadMatrix,
  LoadMatrixStrategy,
  Program,
  ProgramEnvironment,
  ProgramEnvironments,
  ProgramType,
  SourceType,
  UpsertProgramRequest,
} from '../../api/types';

const { Text } = Typography;

/* -------------------------------------------------------------------------- */
/*                              常量与选项配置                                 */
/* -------------------------------------------------------------------------- */

const LANGUAGE_OPTIONS = ['Go', 'Python', 'C++', 'Java', 'Rust', 'TypeScript', 'C#', 'Kotlin', 'C'].map(
  (value) => ({ value, label: value }),
);

const PROGRAM_TYPE_OPTIONS: { value: ProgramType; label: string }[] = [
  { value: 'service', label: 'service（常驻服务）' },
  { value: 'cli', label: 'cli（命令行工具）' },
  { value: 'distributed', label: 'distributed（分布式集群）' },
];

const SOURCE_TYPE_OPTIONS: { value: SourceType; label: string }[] = [
  { value: 'source', label: 'source（源码，由平台编译）' },
  { value: 'binary', label: 'binary（预编译二进制）' },
  { value: 'docker', label: 'docker（现成镜像）' },
];

const ENV_KIND_OPTIONS: { value: EnvironmentKind; label: string; disabled?: boolean }[] = [
  { value: 'local', label: 'local（本机）' },
  { value: 'docker', label: 'docker（容器）' },
  { value: 'remote', label: 'remote（远程，暂不可用）', disabled: true },
];

const NETWORK_OPTIONS: { value: EnvironmentNetwork; label: string }[] = [
  { value: 'bridge', label: 'bridge' },
  { value: 'host', label: 'host' },
];

/** 常用可优化指标（可自由输入其它指标，见 Select mode="tags"）。 */
const MINIMIZE_OPTIONS = [
  { value: 'cpu_seconds', label: 'cpu_seconds（CPU 时间）' },
  { value: 'wall_seconds', label: 'wall_seconds（墙钟耗时）' },
  { value: 'peak_memory_mb', label: 'peak_memory_mb（峰值内存）' },
  { value: 'throughput', label: 'throughput（吞吐量）' },
  { value: 'latency_p99', label: 'latency_p99（P99 延迟）' },
  { value: 'alloc_bytes', label: 'alloc_bytes（内存分配量）' },
];

/** 负载矩阵：默认用例上限、上限的输入上限与权重校验容差（与后端一致）。 */
const DEFAULT_MAX_CASES = 16;
const MAX_CASES_LIMIT = 10000;
const WEIGHT_TOLERANCE = 0.01;
/** 组合数展示上限，避免维度过多时出现无意义的大数。 */
const CASE_COUNT_PREVIEW_CAP = 1000000;

const MATRIX_STRATEGY_OPTIONS: { value: LoadMatrixStrategy; label: string; hint: string }[] = [
  { value: 'cartesian', label: '穷举 cartesian', hint: '按标记参与穷举的维度做笛卡尔积，覆盖全部组合' },
  { value: 'sampling', label: '采样 sampling', hint: '从全部组合中均匀挑 max_cases 个，控制压测规模' },
  { value: 'explicit', label: '手工指定 explicit', hint: '自己列出每个场景的维度取值与权重' },
];

const MATRIX_EVAL_OPTIONS: { value: LoadEvalMethod; label: string; hint: string }[] = [
  { value: 'weighted_mean', label: '加权平均 weighted_mean', hint: '各场景按权重综合，看整体表现' },
  { value: 'worst_case', label: '最差场景 worst_case', hint: '只看最差的那个场景，评估更保守' },
];

/** docker 环境的默认资源限制（与后端默认值保持一致）。 */
const DEFAULT_DOCKER_WORKDIR = '/rsi/work';
const DEFAULT_CPU_LIMIT = 4;
const DEFAULT_MEM_LIMIT_MB = 4096;
const DEFAULT_BUILD_TIMEOUT_SECONDS = 1800;

/** 未隔离提示文案（固定文案，便于前端展示与测试断言）。 */
export const ENV_NOT_ISOLATED_TEXT = '压测客户端与被测程序在同一环境，可能因资源竞争导致测试数据失真。建议将 client 配置为独立环境。';

/** 适配器未声明负载维度时的固定提示文案（便于前端展示与测试断言）。 */
export const LOAD_MATRIX_UNSUPPORTED_TEXT =
  '当前适配器未声明负载维度，不支持负载矩阵。配置矩阵后该程序将只按单一负载压测。';

/* -------------------------------------------------------------------------- */
/*                                  表单类型                                   */
/* -------------------------------------------------------------------------- */

/** 环境变量 k-v 行（表单里用数组表示，提交时收敛为 Record）。 */
interface KeyValuePair {
  key?: string;
  value?: string;
}

interface EnvironmentFormValue {
  kind: EnvironmentKind;
  image?: string;
  /** 与后端 JSON 字段一致：work_dir */
  work_dir?: string;
  cpu_limit?: number;
  mem_limit_mb?: number;
  network?: EnvironmentNetwork;
  env?: KeyValuePair[];
}

interface BuildSpecFormValue {
  source_dir?: string;
  build_command?: string;
  test_command?: string;
  validation_command?: string;
  static_check_command?: string;
  build_timeout_seconds?: number;
}

/** 单个负载用例的表单行：所有维度取值平铺在 params 里，提交时收敛为 Record。 */
interface LoadCaseFormValue {
  name?: string;
  weight?: number;
  params?: Record<string, string>;
}

/** 负载矩阵的表单值。`enabled=false` 表示未配置，提交时不下发 load_matrix。 */
interface LoadMatrixFormValue {
  enabled?: boolean;
  strategy?: LoadMatrixStrategy;
  max_cases?: number;
  evaluation?: LoadEvalMethod;
  cases?: LoadCaseFormValue[];
}

/** 抽屉表单的完整值结构。 */
export interface ProgramFormValues {
  id?: string;
  name?: string;
  language?: string;
  adapter_id?: string;
  program_type?: ProgramType;
  source_type?: SourceType;
  minimize?: string[];
  workers?: number;
  warmup_seconds?: number;
  environments: {
    build: EnvironmentFormValue;
    runtime: EnvironmentFormValue;
    client: EnvironmentFormValue;
  };
  build_spec: BuildSpecFormValue;
  load_matrix?: LoadMatrixFormValue;
}

/* -------------------------------------------------------------------------- */
/*                                 纯函数工具                                   */
/* -------------------------------------------------------------------------- */

/** 空环境（默认 local，但 docker 字段预填默认值，切到 docker 时即可用）。 */
function emptyEnvironment(): EnvironmentFormValue {
  return {
    kind: 'local',
    image: '',
    work_dir: DEFAULT_DOCKER_WORKDIR,
    cpu_limit: DEFAULT_CPU_LIMIT,
    mem_limit_mb: DEFAULT_MEM_LIMIT_MB,
    network: 'bridge',
    env: [],
  };
}

function envRecordToPairs(env?: Record<string, string>): KeyValuePair[] {
  return Object.entries(env ?? {}).map(([key, value]) => ({ key, value }));
}

function pairsToRecord(pairs?: KeyValuePair[]): Record<string, string> {
  const record: Record<string, string> = {};
  for (const pair of pairs ?? []) {
    const key = (pair?.key ?? '').trim();
    if (!key) continue;
    record[key] = pair?.value ?? '';
  }
  return record;
}

function normalizeProgramType(value?: string): ProgramType {
  return value === 'cli' || value === 'distributed' ? value : 'service';
}

function normalizeSourceType(value?: string): SourceType {
  return value === 'binary' || value === 'docker' ? value : 'source';
}

function normalizeEnvKind(value?: string): EnvironmentKind {
  return value === 'docker' || value === 'remote' ? value : 'local';
}

/** 后端环境配置 → 表单值。 */
export function toFormEnvironment(env?: ProgramEnvironment): EnvironmentFormValue {
  const base = emptyEnvironment();
  if (!env) return base;
  return {
    kind: normalizeEnvKind(env.kind),
    image: env.image ?? '',
    work_dir: env.work_dir ?? base.work_dir,
    cpu_limit: env.cpu_limit ?? base.cpu_limit,
    mem_limit_mb: env.mem_limit_mb ?? base.mem_limit_mb,
    network: env.network ?? base.network,
    env: envRecordToPairs(env.env),
  };
}

/** 表单值 → 后端环境配置（local/remote 只保留 kind + env，docker 才带镜像与资源）。 */
function toEnvironmentRequest(env?: EnvironmentFormValue): ProgramEnvironment | undefined {
  if (!env) return undefined;
  const kind = normalizeEnvKind(env.kind);
  const request: ProgramEnvironment = { kind };

  if (kind === 'docker') {
    const image = (env.image ?? '').trim();
    if (image) request.image = image;
    const workDir = (env.work_dir ?? '').trim();
    if (workDir) request.work_dir = workDir;
    if (typeof env.cpu_limit === 'number' && env.cpu_limit > 0) request.cpu_limit = env.cpu_limit;
    if (typeof env.mem_limit_mb === 'number' && env.mem_limit_mb > 0) {
      request.mem_limit_mb = env.mem_limit_mb;
    }
    if (env.network) request.network = env.network;
  }

  const variables = pairsToRecord(env.env);
  if (Object.keys(variables).length > 0) request.env = variables;
  return request;
}

/** 表单值 → 构建/测试/验证契约（空字符串不下发，避免覆盖后端默认值）。 */
function toBuildSpecRequest(spec?: BuildSpecFormValue): BuildSpec {
  const result: BuildSpec = {};
  if (!spec) return result;

  const sourceDir = (spec.source_dir ?? '').trim();
  if (sourceDir) result.source_dir = sourceDir;
  const buildCommand = (spec.build_command ?? '').trim();
  if (buildCommand) result.build_command = buildCommand;
  const testCommand = (spec.test_command ?? '').trim();
  if (testCommand) result.test_command = testCommand;
  const validationCommand = (spec.validation_command ?? '').trim();
  if (validationCommand) result.validation_command = validationCommand;
  const staticCheckCommand = (spec.static_check_command ?? '').trim();
  if (staticCheckCommand) result.static_check_command = staticCheckCommand;
  const timeout = spec.build_timeout_seconds;
  if (typeof timeout === 'number' && timeout > 0) result.build_timeout_seconds = timeout;

  return result;
}

/* ---------------------------- 负载矩阵纯函数 ---------------------------- */

/**
 * 维度有效取值：去空白 + 去重（保持声明顺序）。
 *
 * 与后端 `LoadDimension.EffectiveValues()` 完全一致，保证前端预估的组合数
 * 与后端实际生成的用例数不会出现偏差。
 */
export function effectiveDimensionValues(dimension: LoadDimension): string[] {
  const seen = new Set<string>();
  const values: string[] = [];
  for (const raw of dimension.values ?? []) {
    const value = String(raw ?? '').trim();
    if (!value || seen.has(value)) continue;
    seen.add(value);
    values.push(value);
  }
  return values;
}

/**
 * 维度是否参与穷举。
 *
 * ⚠️ 后端 `full` 带 omitempty：值为 false 时字段不出现，因此必须按「缺省 = false」处理，
 * 不能写成 `dimension.full !== false`（那样会把未声明当成 true）。
 */
export function isDimensionFull(dimension: LoadDimension): boolean {
  return dimension.full === true;
}

/**
 * 拆分「参与穷举」与「固定取默认值」两组维度。
 *
 * 与后端 `SplitLoadDimensions()` 一致：若没有任何维度标记 full，则全部维度参与穷举
 * （否则组合只剩一个用例，失去多负载意义）。
 */
export function splitLoadDimensions(dimensions: LoadDimension[]): {
  enumerated: LoadDimension[];
  fixed: LoadDimension[];
} {
  const safe = dimensions ?? [];
  const anyFull = safe.some(isDimensionFull);
  const enumerated: LoadDimension[] = [];
  const fixed: LoadDimension[] = [];
  for (const dimension of safe) {
    if (!anyFull || isDimensionFull(dimension)) {
      enumerated.push(dimension);
      continue;
    }
    fixed.push(dimension);
  }
  return { enumerated, fixed };
}

/** 预估穷举组合数（各参与穷举维度的有效取值数相乘）；无法预估时返回 0。 */
export function estimateLoadCaseCount(dimensions: LoadDimension[]): number {
  const { enumerated } = splitLoadDimensions(dimensions);
  if (enumerated.length === 0) return 0;
  let total = 1;
  for (const dimension of enumerated) {
    const count = effectiveDimensionValues(dimension).length;
    if (count === 0) return 0;
    total *= count;
    if (total >= CASE_COUNT_PREVIEW_CAP) return CASE_COUNT_PREVIEW_CAP;
  }
  return total;
}

/** 用例权重合计（保留 4 位小数，避免浮点累加噪声）。 */
export function sumCaseWeights(cases?: LoadCaseFormValue[]): number {
  let total = 0;
  for (const row of cases ?? []) {
    const weight = row?.weight;
    if (typeof weight === 'number' && Number.isFinite(weight)) total += weight;
  }
  return Math.round(total * 10000) / 10000;
}

/** 空矩阵表单值（关闭状态）。 */
function emptyLoadMatrixFormValue(): LoadMatrixFormValue {
  return {
    enabled: false,
    strategy: 'cartesian',
    max_cases: DEFAULT_MAX_CASES,
    evaluation: 'weighted_mean',
    cases: [],
  };
}

/**
 * 后端负载矩阵 → 表单值。
 *
 * 未配置（字段缺失 / 空对象）时返回 `enabled=false`，提交时不会下发 load_matrix。
 * 注意：后端按 strategy 生成用例后会**把 cases 一并落库**，因此 cartesian 配置回填时
 * 同时存在 strategy=cartesian 与 cases，此时仍按 strategy 展示（不回退为 explicit）。
 */
export function toFormLoadMatrix(matrix?: LoadMatrix): LoadMatrixFormValue {
  const base = emptyLoadMatrixFormValue();
  if (!matrix) return base;

  const cases = matrix.cases ?? [];
  const configured = cases.length > 0 || Boolean(matrix.strategy) || typeof matrix.max_cases === 'number';
  if (!configured) return base;

  const strategy: LoadMatrixStrategy = matrix.strategy ?? (cases.length > 0 ? 'explicit' : 'cartesian');
  return {
    enabled: true,
    strategy,
    max_cases:
      typeof matrix.max_cases === 'number' && matrix.max_cases > 0 ? Math.floor(matrix.max_cases) : DEFAULT_MAX_CASES,
    evaluation: matrix.evaluation ?? 'weighted_mean',
    cases: cases.map((item) => ({
      name: item.name ?? '',
      weight: typeof item.weight === 'number' ? item.weight : 0,
      params: { ...(item.params ?? {}) },
    })),
  };
}

/** 用例名兜底：由维度取值拼成 `key=value` 形式，与后端的自动命名风格一致。 */
function defaultCaseName(params: Record<string, string>, index: number): string {
  const parts = Object.entries(params).map(([key, value]) => `${key}=${value}`);
  return parts.length > 0 ? parts.join(',') : `case-${index + 1}`;
}

/**
 * 表单值 → 提交用的负载矩阵。
 *
 * 返回 `undefined` 表示「未配置」：调用方必须**完全省略** load_matrix 字段，
 * 这样未配置矩阵的请求体与历史版本逐字节一致。
 */
export function toLoadMatrixRequest(value?: LoadMatrixFormValue): LoadMatrix | undefined {
  if (!value?.enabled) return undefined;

  const strategy: LoadMatrixStrategy = value.strategy ?? 'cartesian';
  const evaluation: LoadEvalMethod = value.evaluation ?? 'weighted_mean';
  const maxCases =
    typeof value.max_cases === 'number' && value.max_cases > 0
      ? Math.floor(value.max_cases)
      : DEFAULT_MAX_CASES;

  if (strategy === 'explicit') {
    const cases: LoadCase[] = (value.cases ?? []).map((row, index) => {
      const params: Record<string, string> = {};
      for (const [rawKey, rawValue] of Object.entries(row?.params ?? {})) {
        const key = rawKey.trim();
        const val = String(rawValue ?? '').trim();
        if (key && val) params[key] = val;
      }
      const weight = typeof row?.weight === 'number' && Number.isFinite(row.weight) ? row.weight : 0;
      return {
        name: (row?.name ?? '').trim() || defaultCaseName(params, index),
        params,
        weight: Math.round(weight * 10000) / 10000,
      };
    });
    return { strategy: 'explicit', evaluation, cases };
  }

  // cartesian / sampling：不下发 cases，交给后端按 Adapter 声明的维度生成并保存
  return { strategy, max_cases: maxCases, evaluation };
}

/** 新增一个用例行的默认值：各维度优先取 Adapter 声明的默认值。 */
function emptyLoadCaseFormValue(dimensions: LoadDimension[]): LoadCaseFormValue {
  const params: Record<string, string> = {};
  for (const dimension of dimensions) {
    const defaultValue = (dimension.default ?? '').trim();
    if (defaultValue) params[dimension.name] = defaultValue;
  }
  return { name: '', weight: 0, params };
}

/** 矩阵配置摘要（列表展示用）；未配置返回 `—`。 */
export function summarizeLoadMatrix(matrix?: LoadMatrix): string {
  const cases = matrix?.cases ?? [];
  if (cases.length === 0) return '—';
  const evaluation = matrix?.evaluation ?? 'weighted_mean';
  return `矩阵 ${cases.length} 例 · ${evaluation === 'worst_case' ? '最差' : '加权'}`;
}

/**
 * 表单值 → 提交请求体。
 *
 * @param values     抽屉表单值
 * @param programId  编辑态的程序 ID（表单里的 ID 为只读展示）
 * @param dimensions 当前 Adapter 声明的负载维度；传空数组表示「不支持矩阵」，
 *                   此时即便表单里残留旧矩阵也不会下发（避免后端 400）。
 */
export function toUpsertRequest(
  values: ProgramFormValues,
  programId?: string,
  dimensions?: LoadDimension[],
): UpsertProgramRequest {
  const environments: ProgramEnvironments = {};
  const build = toEnvironmentRequest(values.environments?.build);
  if (build) environments.build = build;
  const runtime = toEnvironmentRequest(values.environments?.runtime);
  if (runtime) environments.runtime = runtime;
  const client = toEnvironmentRequest(values.environments?.client);
  if (client) environments.client = client;

  const minimize = Array.from(
    new Set((values.minimize ?? []).map((item) => item.trim()).filter((item) => item.length > 0)),
  );

  const request: UpsertProgramRequest = {
    name: (values.name ?? '').trim(),
    language: values.language || 'Go',
    adapter_id: (values.adapter_id ?? '').trim(),
    minimize,
    workers: values.workers ?? 8,
    warmup_seconds: values.warmup_seconds ?? 1,
    program_type: normalizeProgramType(values.program_type),
    source_type: normalizeSourceType(values.source_type),
    environments,
    build_spec: toBuildSpecRequest(values.build_spec),
  };

  // 负载矩阵：未启用 / Adapter 无维度时**不下发该字段**（与历史请求体保持完全一致）。
  const matrixSupported = !dimensions || dimensions.length > 0;
  if (matrixSupported) {
    const loadMatrix = toLoadMatrixRequest(values.load_matrix);
    if (loadMatrix) request.load_matrix = loadMatrix;
  }

  // 新建时允许用户自定义 ID；编辑时以 URL 上的 ID 为准。
  const id = (values.id ?? '').trim() || (programId ?? '').trim();
  if (id) request.id = id;
  return request;
}

/** 环境未隔离判定结果。 */
export interface IsolationCheckResult {
  /** true = 已隔离（不提示）；false = 未隔离（需要警告） */
  isolated: boolean;
  /** 判定原因的补充说明（展示在警告的描述里） */
  detail: string;
}

/**
 * 判断「压测客户端」与「被测程序」是否处于同一环境。
 *
 * 规则（纯前端本地判定，不依赖后端）：
 *  1. 两者 kind 不同 → 已隔离；
 *  2. 都是 docker：镜像相同（含“都未配置镜像”）→ 未隔离；
 *  3. 都是 local（含都未配置，后端按本机处理）→ 未隔离；
 *  4. 其余情况视为已隔离。
 */
export function checkEnvironmentIsolation(
  runtime?: { kind?: EnvironmentKind; image?: string },
  client?: { kind?: EnvironmentKind; image?: string },
): IsolationCheckResult {
  const runtimeKind = normalizeEnvKind(runtime?.kind);
  const clientKind = normalizeEnvKind(client?.kind);
  if (runtimeKind !== clientKind) {
    return { isolated: true, detail: '' };
  }

  if (runtimeKind === 'docker') {
    const runtimeImage = (runtime?.image ?? '').trim();
    const clientImage = (client?.image ?? '').trim();
    if (runtimeImage !== clientImage) {
      return { isolated: true, detail: '' };
    }
    return {
      isolated: false,
      detail: runtimeImage
        ? `runtime 与 client 都在镜像 ${runtimeImage} 里运行，会争抢同一份 CPU / 内存配额。`
        : 'runtime 与 client 都是 docker 环境且未指定镜像，将落到同一个默认容器。',
    };
  }

  if (runtimeKind === 'local') {
    return {
      isolated: false,
      detail: 'runtime 与 client 都是本机（local）环境，二者共享同一台机器的 CPU / 内存 / 磁盘。',
    };
  }

  return { isolated: false, detail: `runtime 与 client 都是 ${runtimeKind} 环境。` };
}

/** 单个环境的一句话摘要（列表展示用）。 */
export function describeEnvironment(env?: ProgramEnvironment): string {
  const kind = normalizeEnvKind(env?.kind);
  if (kind === 'docker') {
    const image = (env?.image ?? '').trim();
    return `docker/${image || '默认镜像'}`;
  }
  return kind;
}

/** 环境配置摘要（按 runtime → client → build 的优先级，列表「执行环境」列用）。 */
export function summarizeEnvironments(environments?: ProgramEnvironments): string[] {
  if (!environments) return [];
  const summary: string[] = [];
  const order: (keyof ProgramEnvironments)[] = ['runtime', 'client', 'build'];
  for (const key of order) {
    const env = environments[key];
    if (!env) continue;
    summary.push(`${key}: ${describeEnvironment(env)}`);
  }
  return summary;
}

/** 表单初始值：新增时给一套可用默认值，编辑时回填后端数据。 */
export function buildInitialValues(program?: Program | null): ProgramFormValues {
  const spec = program?.build_spec ?? {};
  return {
    id: program?.id ?? '',
    name: program?.name ?? '',
    language: program?.language || 'Go',
    adapter_id: program?.adapter_id ?? program?.adapter ?? undefined,
    program_type: normalizeProgramType(program?.program_type),
    source_type: normalizeSourceType(program?.source_type),
    minimize: program?.minimize ?? [],
    workers: program?.workers ?? 8,
    warmup_seconds: program?.warmup_seconds ?? 1,
    environments: {
      build: toFormEnvironment(program?.environments?.build),
      runtime: toFormEnvironment(program?.environments?.runtime),
      client: toFormEnvironment(program?.environments?.client),
    },
    build_spec: {
      source_dir: spec.source_dir ?? '',
      build_command: spec.build_command ?? '',
      test_command: spec.test_command ?? '',
      validation_command: spec.validation_command ?? '',
      static_check_command: spec.static_check_command ?? '',
      build_timeout_seconds: spec.build_timeout_seconds ?? DEFAULT_BUILD_TIMEOUT_SECONDS,
    },
    load_matrix: toFormLoadMatrix(program?.load_matrix),
  };
}

/* -------------------------------------------------------------------------- */
/*                                 Drawer 主体                                 */
/* -------------------------------------------------------------------------- */

export interface ProgramFormDrawerProps {
  open: boolean;
  /** 编辑对象；为空表示新增 */
  program?: Program | null;
  /** 已注册适配器（来自 GET /adapters） */
  adapters: AdapterInfo[];
  /** 适配器列表加载中 */
  adaptersLoading?: boolean;
  /** 提交中（按钮 loading） */
  submitting?: boolean;
  onClose: () => void;
  onSubmit: (body: UpsertProgramRequest) => void;
}

export default function ProgramFormDrawer({
  open,
  program,
  adapters,
  adaptersLoading = false,
  submitting = false,
  onClose,
  onSubmit,
}: ProgramFormDrawerProps) {
  // 表单整体用 ProgramFormValues 收口（见 buildInitialValues / toUpsertRequest），
  // form 实例保持非泛型，便于把环境子表单的 name 路径拼成数组传递。
  const [form] = Form.useForm();
  const editing = Boolean(program?.id);
  const initialValues = useMemo(() => buildInitialValues(program), [program]);

  /**
   * 解析某个适配器声明的负载维度。
   *
   * 优先取适配器列表（GET /adapters 带 load_dimensions，切换适配器即时生效），
   * 回退到程序详情返回的 load_dimensions（适配器列表不可用时仍能回填）。
   */
  const resolveLoadDimensions = (adapterId?: string): LoadDimension[] => {
    const adapter = adapters.find((item) => item.adapter_id === adapterId);
    if (adapter?.load_dimensions && adapter.load_dimensions.length > 0) {
      return adapter.load_dimensions;
    }
    return program?.load_dimensions ?? [];
  };

  const adapterOptions = useMemo(
    () =>
      adapters.map((adapter) => ({
        value: adapter.adapter_id,
        label: (
          <Space size={4} wrap>
            <span>{adapter.name || adapter.adapter_id}</span>
            <Text className="mono" type="secondary" style={{ fontSize: 11 }}>
              {adapter.adapter_id}
            </Text>
            {adapter.capabilities.slice(0, 3).map((capability) => (
              <Tag key={capability} color="blue" style={{ marginInlineEnd: 0 }}>
                {capability}
              </Tag>
            ))}
            {adapter.capabilities.length > 3 && (
              <Tag style={{ marginInlineEnd: 0 }}>+{adapter.capabilities.length - 3}</Tag>
            )}
          </Space>
        ),
      })),
    [adapters],
  );

  const handleFinish = (values: Record<string, unknown>) => {
    const formValues = values as unknown as ProgramFormValues;
    const matrixForm = formValues.load_matrix;
    const dimensions = resolveLoadDimensions(form.getFieldValue('adapter_id') as string | undefined);

    // 手工指定的矩阵先在本地拦一道，给出比后端 400 更直观的提示。
    if (dimensions.length > 0 && matrixForm?.enabled && (matrixForm.strategy ?? 'cartesian') === 'explicit') {
      const cases = matrixForm.cases ?? [];
      if (cases.length === 0) {
        message.error('手工指定的负载矩阵至少需要 1 个用例');
        return;
      }
      const total = sumCaseWeights(cases);
      if (Math.abs(total - 1) > WEIGHT_TOLERANCE) {
        message.error(`用例权重之和必须为 1（当前 ${total.toFixed(2)}）`);
        return;
      }
    }

    const body = toUpsertRequest(formValues, program?.id, dimensions);
    // 便于联调排查请求体结构（不输出敏感环境变量以外的内容）。
    console.debug('[ProgramFormDrawer] 提交请求体', JSON.stringify(body, null, 2));
    onSubmit(body);
  };

  return (
    <Drawer
      title={editing ? `编辑程序 · ${program?.name ?? program?.id}` : '新增程序'}
      width={640}
      open={open}
      onClose={onClose}
      destroyOnHidden
      extra={
        <Space>
          <Button onClick={onClose}>取消</Button>
          <Button type="primary" loading={submitting} onClick={() => form.submit()}>
            {editing ? '保存' : '创建'}
          </Button>
        </Space>
      }
    >
      <Form
        // 切换编辑对象 / 重新打开时用 key 强制重挂载，保证 initialValues 生效
        key={`${program?.id ?? 'new'}-${open ? 'open' : 'closed'}`}
        form={form}
        layout="vertical"
        initialValues={initialValues as unknown as Record<string, unknown>}
        onFinish={handleFinish}
        requiredMark
      >
        <SectionTitle text="基本信息" />
        <Form.Item
          name="name"
          label="程序名称"
          rules={[{ required: true, whitespace: true, message: '请输入程序名称' }]}
        >
          <Input placeholder="如 我的订单服务" />
        </Form.Item>

        <Row gutter={12}>
          <Col span={12}>
            <Form.Item
              name="id"
              label="程序 ID"
              tooltip={editing ? '程序 ID 创建后不可修改' : '留空则由后端自动生成'}
              rules={[
                {
                  // 与后端 programIDPattern 保持一致：字母数字开头，允许 . _ -，最长 64；
                  // 留空表示由后端自动生成，故空值放行。
                  validator: (_, value: unknown) => {
                    const id = typeof value === 'string' ? value.trim() : '';
                    if (!id) return Promise.resolve();
                    return /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(id)
                      ? Promise.resolve()
                      : Promise.reject(new Error('仅允许字母数字开头，可含 . _ -，最长 64 位'));
                  },
                },
              ]}
            >
              <Input className="mono" disabled={editing} placeholder="留空自动生成，如 my-order-service" />
            </Form.Item>
          </Col>
          <Col span={12}>
            <Form.Item name="language" label="语言" rules={[{ required: true, message: '请选择语言' }]}>
              <Select placeholder="选择开发语言" options={LANGUAGE_OPTIONS} />
            </Form.Item>
          </Col>
        </Row>

        <Form.Item
          name="adapter_id"
          label="适配器"
          rules={[{ required: true, message: '请选择适配器' }]}
          extra="适配器决定如何发现参数、采集指标与验证正确性"
        >
          <Select
            showSearch
            optionFilterProp="value"
            loading={adaptersLoading}
            placeholder={adaptersLoading ? '加载适配器…' : '选择适配器'}
            options={adapterOptions}
            notFoundContent={adaptersLoading ? '加载中…' : '暂无已注册适配器，请先在「适配器」页签注册'}
          />
        </Form.Item>

        <Row gutter={12}>
          <Col span={12}>
            <Form.Item name="program_type" label="程序类型" rules={[{ required: true, message: '请选择程序类型' }]}>
              <Select options={PROGRAM_TYPE_OPTIONS} />
            </Form.Item>
          </Col>
          <Col span={12}>
            <Form.Item name="source_type" label="源码类型" rules={[{ required: true, message: '请选择源码类型' }]}>
              <Select options={SOURCE_TYPE_OPTIONS} />
            </Form.Item>
          </Col>
        </Row>

        <Form.Item
          name="minimize"
          label="可优化指标"
          tooltip="发起优化时可从中选择优化目标，至少 1 个"
          rules={[
            {
              validator: (_, value: unknown) => {
                if (Array.isArray(value) && value.filter((item) => String(item).trim()).length > 0) {
                  return Promise.resolve();
                }
                return Promise.reject(new Error('请至少填写 1 个可优化指标'));
              },
            },
          ]}
          extra="内置常用指标，也可直接输入自定义指标后回车（如 cpu_ns_per_op）"
        >
          <Select mode="tags" placeholder="选择或输入指标" options={MINIMIZE_OPTIONS} tokenSeparators={[',', ' ']} />
        </Form.Item>

        <Row gutter={12}>
          <Col span={12}>
            <Form.Item name="workers" label="Workers" tooltip="并行压测 worker 数量">
              <InputNumber min={1} max={512} style={{ width: '100%' }} addonAfter="个" />
            </Form.Item>
          </Col>
          <Col span={12}>
            <Form.Item name="warmup_seconds" label="预热秒数" tooltip="正式采样前的预热时长">
              <InputNumber min={0} max={600} style={{ width: '100%' }} addonAfter="秒" />
            </Form.Item>
          </Col>
        </Row>

        <Divider style={{ margin: '4px 0 12px' }} />

        {/* 环境未隔离警告：随表单值实时变化 */}
        <Form.Item
          noStyle
          shouldUpdate={(prev: ProgramFormValues, cur: ProgramFormValues) =>
            prev.environments?.runtime?.kind !== cur.environments?.runtime?.kind ||
            prev.environments?.runtime?.image !== cur.environments?.runtime?.image ||
            prev.environments?.client?.kind !== cur.environments?.client?.kind ||
            prev.environments?.client?.image !== cur.environments?.client?.image
          }
        >
          {({ getFieldValue }) => {
            const environments = getFieldValue('environments') as ProgramFormValues['environments'] | undefined;
            const check = checkEnvironmentIsolation(environments?.runtime, environments?.client);
            if (check.isolated) return null;
            return (
              <Alert
                type="warning"
                showIcon
                style={{ marginBottom: 12 }}
                message={ENV_NOT_ISOLATED_TEXT}
                description={
                  <Space direction="vertical" size={2}>
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      {check.detail}
                    </Text>
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      建议：client 改为 docker（独立镜像）或 local，避免与 runtime 共用资源。
                    </Text>
                  </Space>
                }
              />
            );
          }}
        </Form.Item>

        <SectionTitle text="执行环境" hint="编译 / 运行 / 压测客户端三类环境，默认全部折叠；不配置时按本机环境执行" />
        <Collapse
          size="small"
          style={{ marginBottom: 16 }}
          items={[
            {
              key: 'env-build',
              label: '编译环境 build',
              children: <EnvSection basePath={['environments', 'build']} />,
            },
            {
              key: 'env-runtime',
              label: '运行环境 runtime（被测程序）',
              children: <EnvSection basePath={['environments', 'runtime']} />,
            },
            {
              key: 'env-client',
              label: '压测客户端 client',
              children: <EnvSection basePath={['environments', 'client']} />,
            },
          ]}
        />

        <Form.Item
          noStyle
          shouldUpdate={(prev: ProgramFormValues, cur: ProgramFormValues) =>
            prev.adapter_id !== cur.adapter_id || prev.load_matrix !== cur.load_matrix
          }
        >
          {({ getFieldValue }) => {
            // getFieldValue 直读表单 store（不依赖副作用），首帧即为回填值，避免闪烁
            const dimensions = resolveLoadDimensions(getFieldValue('adapter_id') as string | undefined);
            const matrix = (getFieldValue('load_matrix') as LoadMatrixFormValue | undefined) ?? {};
            return (
              <>
                <SectionTitle
                  text="负载矩阵"
                  hint="为同一程序配置多个负载场景（并发 / 数据规模等），按维度组合穷举或采样后综合评估；不启用时按单一负载压测"
                />
                <Collapse
                  size="small"
                  style={{ marginBottom: 16 }}
                  items={[
                    {
                      key: 'load-matrix',
                      label:
                        dimensions.length === 0
                          ? '负载矩阵（当前适配器不支持）'
                          : '负载矩阵（多负载场景）',
                      // 折叠时也保持挂载：表单值需要参与提交，且预估 / 权重提示依赖实时值
                      forceRender: true,
                      children: (
                        <LoadMatrixSection dimensions={dimensions} form={form} matrix={matrix} />
                      ),
                    },
                  ]}
                />
              </>
            );
          }}
        </Form.Item>

        <SectionTitle text="构建配置" hint="声明「怎么编译、怎么测试、怎么验证」，留空则使用适配器内置默认" />
        <Collapse
          size="small"
          items={[
            {
              key: 'build-spec',
              label: '构建 / 测试 / 验证',
              children: (
                <Space direction="vertical" size={12} style={{ width: '100%' }}>
                  <Form.Item name={['build_spec', 'source_dir']} label="源码目录" style={{ marginBottom: 0 }}>
                    <Input className="mono" placeholder="相对项目根，如 . 或 cmd/app" />
                  </Form.Item>
                  <Form.Item name={['build_spec', 'build_command']} label="构建命令（shell）" style={{ marginBottom: 0 }}>
                    <Input.TextArea rows={2} placeholder="如 go build -o bin/app ./cmd/app" />
                  </Form.Item>
                  <Form.Item
                    name={['build_spec', 'build_timeout_seconds']}
                    label="构建超时（秒）"
                    style={{ marginBottom: 0 }}
                    extra="大型项目编译可能需要 30 分钟以上"
                  >
                    <InputNumber min={30} max={21600} style={{ width: '100%' }} addonAfter="秒" />
                  </Form.Item>
                  <Form.Item name={['build_spec', 'test_command']} label="测试命令（shell）" style={{ marginBottom: 0 }}>
                    <Input.TextArea rows={2} placeholder="如 go test ./..." />
                  </Form.Item>
                  <Form.Item
                    name={['build_spec', 'validation_command']}
                    label="正确性验证命令（shell，退出码 0 = 通过）"
                    style={{ marginBottom: 0 }}
                  >
                    <Input.TextArea rows={2} placeholder="如 curl -f http://localhost:8080/health" />
                  </Form.Item>
                  <Form.Item
                    name={['build_spec', 'static_check_command']}
                    label="静态检查命令（shell，可选）"
                    style={{ marginBottom: 0 }}
                  >
                    <Input placeholder="如 go vet ./...，留空用语言默认" />
                  </Form.Item>
                </Space>
              ),
            },
          ]}
        />
      </Form>
    </Drawer>
  );
}

/* -------------------------------------------------------------------------- */
/*                                  子组件                                     */
/* -------------------------------------------------------------------------- */

function SectionTitle({ text, hint }: { text: string; hint?: string }) {
  return (
    <div style={{ margin: '0 0 12px' }}>
      <Text strong style={{ fontSize: 14 }}>
        {text}
      </Text>
      {hint && (
        <div>
          <Text type="secondary" style={{ fontSize: 12 }}>
            {hint}
          </Text>
        </div>
      )}
    </div>
  );
}

/** 负载矩阵面板：维度预览 + 生成策略 + 评价方式 + 用例上限 / 手工用例。 */
function LoadMatrixSection({
  dimensions,
  form,
  matrix = {},
}: {
  dimensions: LoadDimension[];
  /** 表单实例：仅用于「平均分配权重」这类一次性写回操作 */
  form: FormInstance;
  /** 当前的 load_matrix 表单值（由外层 shouldUpdate 提供，保证实时刷新） */
  matrix?: LoadMatrixFormValue;
}) {
  const { enumerated } = useMemo(() => splitLoadDimensions(dimensions), [dimensions]);
  const estimated = useMemo(() => estimateLoadCaseCount(dimensions), [dimensions]);
  const dimensionColumns = useMemo(() => buildDimensionColumns(enumerated), [enumerated]);

  // full 在后端是 omitempty：false 时字段不出现，故只认显式的 true
  const enabled = matrix.enabled === true;
  const strategy: LoadMatrixStrategy = matrix.strategy ?? 'cartesian';
  const evaluation: LoadEvalMethod = matrix.evaluation ?? 'weighted_mean';
  const maxCases =
    typeof matrix.max_cases === 'number' && matrix.max_cases > 0
      ? Math.floor(matrix.max_cases)
      : DEFAULT_MAX_CASES;
  const cases = matrix.cases ?? [];
  const weightSum = sumCaseWeights(cases);

  // 适配器未声明维度：只提示，不展示任何矩阵配置项（也绝不因校验失败卡住提交）。
  if (dimensions.length === 0) {
    return (
      <Alert
        type="info"
        showIcon
        message={LOAD_MATRIX_UNSUPPORTED_TEXT}
        description={
          <Text type="secondary" style={{ fontSize: 12 }}>
            如需多负载压测，请在 Adapter Manifest 中声明 load_dimensions。
          </Text>
        }
      />
    );
  }

  const overflow = strategy === 'cartesian' && estimated > maxCases;
  const anyFull = enumerated.some(isDimensionFull);

  const previewText = (() => {
    if (estimated <= 0) return '无法预估（存在没有有效取值的维度）';
    if (strategy === 'sampling') {
      return `全组合 ${estimated} 例，采样后 ${Math.min(estimated, maxCases)} 例`;
    }
    return `预计生成 ${estimated} 例`;
  })();

  const handleEqualizeWeights = () => {
    const list = (form.getFieldValue(['load_matrix', 'cases']) as LoadCaseFormValue[] | undefined) ?? [];
    if (list.length === 0) return;
    const shared = Math.floor((1 / list.length) * 10000) / 10000;
    const next = list.map((row, index) => ({
      ...row,
      // 最后一行吃掉舍入误差，保证合计恰好为 1
      weight:
        index === list.length - 1
          ? Math.round((1 - shared * (list.length - 1)) * 10000) / 10000
          : shared,
    }));
    form.setFieldValue(['load_matrix', 'cases'], next);
  };

  return (
    <Space direction="vertical" size={12} style={{ width: '100%' }}>
      {/* a) 维度预览表：只读，帮用户理解「能配什么」 */}
      <Table<LoadDimension>
        size="small"
        rowKey="name"
        pagination={false}
        dataSource={dimensions}
        columns={dimensionColumns}
      />
      {!anyFull && (
        <Text type="secondary" style={{ fontSize: 12 }}>
          适配器未显式标记穷举维度，默认全部维度参与穷举。
        </Text>
      )}

      <Form.Item
        name={['load_matrix', 'enabled']}
        label="启用负载矩阵"
        valuePropName="checked"
        style={{ marginBottom: 0 }}
        extra="默认关闭：关闭时按单一负载压测，提交的请求体与未配置矩阵时完全一致"
      >
        <Switch checkedChildren="启用" unCheckedChildren="关闭" />
      </Form.Item>

      {!enabled && (
        <Text type="secondary" style={{ fontSize: 12 }}>
          启用后可选择生成策略、评价方式与用例权重。
        </Text>
      )}

      {enabled && (
        <>
          {/* b) 生成策略 */}
          <Form.Item name={['load_matrix', 'strategy']} label="生成策略" style={{ marginBottom: 0 }}>
            <Radio.Group>
              <Space direction="vertical" size={4}>
                {MATRIX_STRATEGY_OPTIONS.map((option) => (
                  <Radio key={option.value} value={option.value}>
                    <Space size={6}>
                      <span>{option.label}</span>
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        {option.hint}
                      </Text>
                    </Space>
                  </Radio>
                ))}
              </Space>
            </Radio.Group>
          </Form.Item>

          {/* c) 评价方式 */}
          <Form.Item name={['load_matrix', 'evaluation']} label="评价方式" style={{ marginBottom: 0 }}>
            <Radio.Group>
              <Space direction="vertical" size={4}>
                {MATRIX_EVAL_OPTIONS.map((option) => (
                  <Radio key={option.value} value={option.value}>
                    <Space size={6}>
                      <span>{option.label}</span>
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        {option.hint}
                      </Text>
                    </Space>
                  </Radio>
                ))}
              </Space>
            </Radio.Group>
          </Form.Item>
          {evaluation === 'worst_case' && (
            <Text type="secondary" style={{ fontSize: 12 }}>
              最差场景模式下仍会跑完全部用例，最终只取最差的那个场景作为评估结果（权重仅参与展示）。
            </Text>
          )}

          {/* d) 用例上限 + 实时预估（穷举 / 采样） */}
          {strategy !== 'explicit' && (
            <>
              <Row gutter={12} align="top">
                <Col span={10}>
                  <Form.Item
                    name={['load_matrix', 'max_cases']}
                    label="用例上限 max_cases"
                    style={{ marginBottom: 0 }}
                    extra="组合数超过此上限会拒绝"
                  >
                    <InputNumber min={1} max={MAX_CASES_LIMIT} style={{ width: '100%' }} addonAfter="例" />
                  </Form.Item>
                </Col>
                <Col span={14}>
                  <div style={{ paddingTop: 32 }}>
                    <Text type={overflow ? 'danger' : 'secondary'} style={{ fontSize: 12 }}>
                      {previewText}
                    </Text>
                  </div>
                </Col>
              </Row>
              {overflow && (
                <Alert
                  type="warning"
                  showIcon
                  message={`组合数 ${estimated} 超过上限 ${maxCases}，请调大上限或改用采样`}
                />
              )}
            </>
          )}

          {/* e) 手工指定用例 */}
          {strategy === 'explicit' && (
            <Space direction="vertical" size={8} style={{ width: '100%' }}>
              <div>
                <Text strong style={{ fontSize: 13 }}>
                  用例清单
                </Text>
                <div>
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    每行 = 一个负载场景；未选的维度由适配器取默认值
                  </Text>
                </div>
              </div>
              <Form.List name={['load_matrix', 'cases']}>
                {(fields, { add, remove }) => (
                  <Space direction="vertical" size={8} style={{ width: '100%' }}>
                    {fields.map(({ key, name, ...restField }) => (
                      <Space key={key} align="baseline" wrap style={{ width: '100%' }}>
                        <Form.Item {...restField} name={[name, 'name']} style={{ marginBottom: 0 }}>
                          <Input placeholder="用例名（可留空）" style={{ width: 140 }} />
                        </Form.Item>
                        {dimensions.map((dimension) => (
                          <Form.Item
                            {...restField}
                            key={dimension.name}
                            name={[name, 'params', dimension.name]}
                            style={{ marginBottom: 0 }}
                          >
                            <Select
                              allowClear
                              placeholder={dimension.label || dimension.name}
                              style={{ width: 130 }}
                              options={effectiveDimensionValues(dimension).map((value) => ({
                                value,
                                label: `${dimension.name}=${value}`,
                              }))}
                            />
                          </Form.Item>
                        ))}
                        <Form.Item {...restField} name={[name, 'weight']} style={{ marginBottom: 0 }}>
                          <InputNumber
                            min={0}
                            max={1}
                            step={0.05}
                            precision={2}
                            placeholder="权重"
                            style={{ width: 96 }}
                            addonAfter="权重"
                          />
                        </Form.Item>
                        <MinusCircleOutlined onClick={() => remove(name)} style={{ color: '#ff4d4f' }} />
                      </Space>
                    ))}
                    <Space size={12} wrap>
                      <Button
                        type="dashed"
                        size="small"
                        icon={<PlusOutlined />}
                        onClick={() => add(emptyLoadCaseFormValue(dimensions))}
                      >
                        添加用例
                      </Button>
                      <Button size="small" onClick={handleEqualizeWeights} disabled={cases.length === 0}>
                        平均分配权重
                      </Button>
                    </Space>
                  </Space>
                )}
              </Form.List>
              <Text
                type={Math.abs(weightSum - 1) <= WEIGHT_TOLERANCE ? 'secondary' : 'danger'}
                style={{ fontSize: 12 }}
              >
                权重合计 {weightSum.toFixed(2)}
                {Math.abs(weightSum - 1) > WEIGHT_TOLERANCE ? '（必须为 1，可用「平均分配权重」一键修正）' : ''}
              </Text>
            </Space>
          )}
        </>
      )}
    </Space>
  );
}

/** 维度预览表的列定义（是否参与穷举按 splitLoadDimensions 的结果判定）。 */
function buildDimensionColumns(enumerated: LoadDimension[]) {
  const enumeratedNames = new Set(enumerated.map((dimension) => dimension.name));
  return [
    {
      title: '维度',
      dataIndex: 'name',
      render: (_: unknown, dimension: LoadDimension) => (
        <Space direction="vertical" size={0}>
          <Text strong className="mono" style={{ fontSize: 12 }}>
            {dimension.name}
          </Text>
          {(dimension.label || dimension.unit) && (
            <Text type="secondary" style={{ fontSize: 11 }}>
              {dimension.label ?? ''}
              {dimension.unit ? `（${dimension.unit}）` : ''}
            </Text>
          )}
        </Space>
      ),
    },
    {
      title: '说明',
      dataIndex: 'description',
      render: (description?: string) => (
        <Text type="secondary" style={{ fontSize: 12 }}>
          {description || '—'}
        </Text>
      ),
    },
    {
      title: '可选值',
      dataIndex: 'values',
      render: (_: unknown, dimension: LoadDimension) => {
        const values = effectiveDimensionValues(dimension);
        if (values.length === 0) return <Text type="secondary">—</Text>;
        const defaultValue = (dimension.default ?? '').trim();
        return (
          <Space size={4} wrap>
            {values.map((value) => (
              <Tag
                key={value}
                color={value === defaultValue ? 'blue' : undefined}
                className="mono"
                style={{ marginInlineEnd: 0, fontSize: 11 }}
              >
                {value}
              </Tag>
            ))}
          </Space>
        );
      },
    },
    {
      title: '是否参与穷举',
      key: 'full',
      width: 130,
      render: (_: unknown, dimension: LoadDimension) => {
        if (enumeratedNames.has(dimension.name)) {
          return (
            <Tag color="green" style={{ marginInlineEnd: 0 }}>
              参与穷举
            </Tag>
          );
        }
        const defaultValue = (dimension.default ?? '').trim();
        return (
          <Tag style={{ marginInlineEnd: 0 }}>固定 {defaultValue || '默认值'}</Tag>
        );
      },
    },
  ];
}

/** 单个环境子表单：环境类型 + （docker 时的）镜像/资源/网络 + 环境变量。 */
function EnvSection({ basePath }: { basePath: (string | number)[] }) {
  return (
    <Space direction="vertical" size={12} style={{ width: '100%' }}>
      <Row gutter={12}>
        <Col span={12}>
          <Form.Item
            name={[...basePath, 'kind']}
            label="环境类型"
            style={{ marginBottom: 0 }}
            rules={[{ required: true, message: '请选择环境类型' }]}
          >
            <Select options={ENV_KIND_OPTIONS} />
          </Form.Item>
        </Col>
      </Row>

      {/* docker 专属字段：仅在 kind === 'docker' 时渲染 */}
      <Form.Item
        noStyle
        shouldUpdate={(prev, cur) => prev !== cur}
      >
        {({ getFieldValue }) => {
          const kind = getFieldValue([...basePath, 'kind']) as EnvironmentKind | undefined;
          if (normalizeEnvKind(kind) !== 'docker') return null;
          return (
            <Space direction="vertical" size={12} style={{ width: '100%' }}>
              <Form.Item
                name={[...basePath, 'image']}
                label="镜像"
                style={{ marginBottom: 0 }}
                rules={[{ required: true, whitespace: true, message: '请填写 docker 镜像' }]}
              >
                <Input className="mono" placeholder="如 golang:1.22 或 myservice:latest" />
              </Form.Item>
              <Row gutter={12}>
                <Col span={12}>
                  <Form.Item name={[...basePath, 'work_dir']} label="容器工作目录" style={{ marginBottom: 0 }}>
                    <Input className="mono" placeholder={DEFAULT_DOCKER_WORKDIR} />
                  </Form.Item>
                </Col>
                <Col span={12}>
                  <Form.Item name={[...basePath, 'network']} label="网络" style={{ marginBottom: 0 }}>
                    <Select options={NETWORK_OPTIONS} />
                  </Form.Item>
                </Col>
              </Row>
              <Row gutter={12}>
                <Col span={12}>
                  <Form.Item name={[...basePath, 'cpu_limit']} label="CPU 限制" style={{ marginBottom: 0 }}>
                    <InputNumber min={0.1} max={128} step={1} style={{ width: '100%' }} addonAfter="核" />
                  </Form.Item>
                </Col>
                <Col span={12}>
                  <Form.Item name={[...basePath, 'mem_limit_mb']} label="内存限制" style={{ marginBottom: 0 }}>
                    <InputNumber min={64} max={1048576} step={512} style={{ width: '100%' }} addonAfter="MB" />
                  </Form.Item>
                </Col>
              </Row>
            </Space>
          );
        }}
      </Form.Item>

      <div>
        <div style={{ marginBottom: 8 }}>
          <Text strong style={{ fontSize: 13 }}>
            环境变量
          </Text>
        </div>
        <Form.List name={[...basePath, 'env']}>
          {(fields, { add, remove }) => (
            <Space direction="vertical" size={8} style={{ width: '100%' }}>
              {fields.map(({ key, name, ...restField }) => (
                <Space key={key} align="baseline" style={{ width: '100%' }}>
                  <Form.Item
                    {...restField}
                    name={[name, 'key']}
                    style={{ marginBottom: 0 }}
                    rules={[{ required: true, whitespace: true, message: '变量名不能为空' }]}
                  >
                    <Input className="mono" placeholder="KEY" style={{ width: 190 }} />
                  </Form.Item>
                  <Form.Item {...restField} name={[name, 'value']} style={{ marginBottom: 0 }}>
                    <Input className="mono" placeholder="value" style={{ width: 220 }} />
                  </Form.Item>
                  <MinusCircleOutlined onClick={() => remove(name)} style={{ color: '#ff4d4f' }} />
                </Space>
              ))}
              <Button type="dashed" size="small" icon={<PlusOutlined />} onClick={() => add({ key: '', value: '' })}>
                添加环境变量
              </Button>
            </Space>
          )}
        </Form.List>
      </div>
    </Space>
  );
}
