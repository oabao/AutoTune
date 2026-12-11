/**
 * 前端与后端 API 的契约类型。
 * 对齐 ControlPlane §13 与 optimizer 领域模型，字段为后端产出的干净 snake_case DTO。
 */

export interface Parameter {
  name: string;
  type: 'integer' | 'float' | 'boolean' | 'enum';
  min?: number;
  max?: number;
  step?: number;
  enum?: string[];
  default?: unknown;
}

export interface Constraint {
  metric: string;
  operator: '>=' | '<=' | '>' | '<' | '==';
  value: number;
}

export interface ObjectRef {
  kind: string;
  id: string;
}

export interface Goal {
  object?: ObjectRef;
  goal_id?: string;
  minimize: string[];
  constraints: Constraint[];
  max_experiments: number;
}

/** 程序类型：常驻服务 / 命令行工具 / 分布式集群。 */
export type ProgramType = 'service' | 'cli' | 'distributed';

/** 源码交付形态：预编译二进制 / 镜像 / 源码。 */
export type SourceType = 'binary' | 'docker' | 'source';

/** 执行环境类型：本机 / docker 容器 / 远程（暂未支持）。 */
export type EnvironmentKind = 'local' | 'docker' | 'remote';

/** docker 网络模式。 */
export type EnvironmentNetwork = 'bridge' | 'host';

/**
 * 单个执行环境的配置。
 * `local` / `remote` 只使用 `env`；`docker` 额外使用镜像、工作目录、资源限制与网络。
 */
export interface ProgramEnvironment {
  kind: EnvironmentKind;
  /** docker 镜像（如 golang:1.22） */
  image?: string;
  /** 容器内工作目录（默认 /rsi/work，后端字段为 work_dir） */
  work_dir?: string;
  /** CPU 核数限制 */
  cpu_limit?: number;
  /** 内存限制（MB） */
  mem_limit_mb?: number;
  /** 网络模式 */
  network?: EnvironmentNetwork;
  /** 环境变量 */
  env?: Record<string, string>;
}

/** 三类环境：编译 build / 运行 runtime / 压测客户端 client。 */
export interface ProgramEnvironments {
  build?: ProgramEnvironment;
  runtime?: ProgramEnvironment;
  client?: ProgramEnvironment;
}

/* -------------------------------- 负载矩阵 -------------------------------- */

/** 用例生成策略：显式指定 / 笛卡尔积穷举 / 均匀采样。 */
export type LoadMatrixStrategy = 'explicit' | 'cartesian' | 'sampling';

/** 多用例结果的聚合方式：加权平均 / 最差场景。 */
export type LoadEvalMethod = 'weighted_mean' | 'worst_case';

/**
 * 负载维度：由 Adapter Manifest 声明，平台不理解业务语义。
 *
 * 注意 `full` 在后端为 omitempty：**false 时该字段不出现**，前端必须按「缺省 = false」处理。
 */
export interface LoadDimension {
  /** 维度标识（用例 params 的 key） */
  name: string;
  /** 可读名称 */
  label?: string;
  /** 单位（纯展示） */
  unit?: string;
  /** 候选取值（字符串） */
  values: string[];
  /** 默认取值，必须落在 values 内 */
  default?: string;
  /** 是否必须由用户显式指定 */
  required?: boolean;
  /** 是否参与穷举；缺省视为 false */
  full?: boolean;
  /** 维度说明（纯展示） */
  description?: string;
}

/** 一个具体负载场景：维度取值 + 权重。 */
export interface LoadCase {
  name: string;
  params: Record<string, string>;
  weight: number;
}

/** 负载矩阵配置（承载多负载场景）。 */
export interface LoadMatrix {
  /** 用例清单；省略时由后端按 strategy + 维度自动生成 */
  cases?: LoadCase[];
  strategy?: LoadMatrixStrategy;
  /** 自动生成时的用例上限 */
  max_cases?: number;
  evaluation?: LoadEvalMethod;
}

/** 新增 / 编辑程序的请求体（POST /programs、PUT /programs/:id）。 */
export interface UpsertProgramRequest {
  /** 留空由后端自动生成；编辑时忽略 */
  id?: string;
  name: string;
  language: string;
  /** 适配器 ID（adapter.adapter_id） */
  adapter_id: string;
  /** 可优化指标，至少 1 个 */
  minimize: string[];
  workers: number;
  warmup_seconds: number;
  program_type: ProgramType;
  source_type: SourceType;
  environments: ProgramEnvironments;
  build_spec: BuildSpec;
  /** 负载矩阵（未配置时省略该字段，后端保持单场景历史路径） */
  load_matrix?: LoadMatrix;
}

export interface EvolutionTarget {
  kind: 'PARAM' | 'PATH' | 'MODULE' | 'TOPOLOGY';
  value: string;
}

export interface VerificationContract {
  id: string;
  version: number;
  level: string;
  changes: string[];
  targets: string[];
  evidence: string;
  correctness: string;
  method: string;
  min_rounds: number;
  metric_effects?: Record<string, number>;
}

export interface EvolutionContract {
  approved_verification?: Record<string, {
    definition: VerificationContract;
    approved_hash: string;
    approved_by: string;
  }>;
  version: number;
  hash: string;
  declared: boolean;
  max_level: string;
  scopes: string[] | null;
  allowed_change_types: string[] | null;
  forbidden_targets: EvolutionTarget[] | null;
  verification_by_level: Record<string, string> | null;
  priors: Array<{ level: string; change_types: string[] | null; items: string[] | null }> | null;
  approval_level: string;
  approval_roles: string[] | null;
}

export interface EvolutionContractResponse {
  verification_contracts?: Record<string, VerificationContract>;
  verification_hashes?: Record<string, string>;
  /** GET 返回主 Adapter 的声明检查。PUT 或较早版本的 GET 可省略。 */
  feasibility?: { status: 'VERIFIED' | 'UNVERIFIED'; reason: string };
  declared: boolean;
  contract: EvolutionContract;
  evolution_version: number;
  /** 原样保留 HTTP ETag，供下次 If-Match 使用。 */
  etag: string | null;
}

export interface CandidateAdmissionRequest {
  stage: 'STAGE_BRANCH' | 'STAGE_PRESCREEN' | 'STAGE_EXECUTION';
  facts: { kind: string; level: string; touched_scopes: string[]; targets: EvolutionTarget[] };
  binding?: { writes: EvolutionTarget[]; contract_hash?: string; facts_hash?: string; payload_hash?: string };
}

export interface AdmissionResult {
  verdict: 'PASS' | 'REJECTED' | 'INVALID';
  code: string;
  reason: string;
  effective_level: string;
  declared: boolean;
  contract: EvolutionContract;
}

export interface Program {
  id: string;
  name: string;
  language: string;
  minimize: string[];
  status: string;
  adapter: string;
  /** 适配器 ID（与 `adapter` 展示名并存，老数据可能缺失） */
  adapter_id?: string;
  program_type?: ProgramType | string;
  source_type?: SourceType | string;
  workers?: number;
  warmup_seconds?: number;
  /** 三类执行环境配置 */
  environments?: ProgramEnvironments;
  /** 构建 / 测试 / 验证契约 */
  build_spec?: BuildSpec;
  evolution_contract?: EvolutionContract;
  /** 用户配置的负载矩阵（未配置时字段省略） */
  load_matrix?: LoadMatrix;
  /** 该程序 Adapter 声明的负载维度（未声明时字段省略） */
  load_dimensions?: LoadDimension[];
  /** 内置程序：不可删除 */
  builtin?: boolean;
}

export interface FunctionInfo {
  name: string;
  line_start?: number;
  line_end?: number;
  calls?: string[];
}

export interface DomainCapability {
  name: string;
  label: string;
  description: string;
  available: boolean;
}

export interface DiscoveryReport {
  program_id: string;
  language: string;
  module: string;
  go_version?: string;
  parameters: Parameter[];
  capabilities: string[];
  limitations: string[];
  functions?: FunctionInfo[];
  dependencies?: string[];
  domain_capabilities?: DomainCapability[];
}

export interface ComponentOpResult {
  status: string;
  metrics?: Record<string, { value: number; unit?: string }>;
  data?: Record<string, unknown>;
  error?: string;
}

export interface InvariantRule {
  name: string;
  left_field: string;
  operator: string;
  right_field: string;
}

export interface CorrectnessCheck {
  type: string;
  name: string;
  command?: string;
  success_condition?: string;
  mandatory: boolean;
  failure_policy?: string;
  reference_file?: string;
  rules?: InvariantRule[];
}

export interface BuildSpec {
  source_dir?: string;
  build_system?: string;
  build_command?: string;
  /** 构建超时秒数（大型项目编译可能需要 30 分钟以上，默认 1800） */
  build_timeout_seconds?: number;
  test_command?: string;
  validation_command?: string;
  static_check_command?: string;
  deploy_type?: string;
  deploy_spec?: string;
  checks?: CorrectnessCheck[];
}

export interface Candidate {
  candidate_id: string;
  parent_id: string;
  config: Record<string, unknown>;
  classification: string;
  metrics: Record<string, number>;
  correctness: boolean;
}

export interface MetricStats {
  mean: number;
  median: number;
  stddev: number;
}

export interface Experiment {
  experiment_id: string;
  candidate_id: string;
  status: string;
  rounds: number;
  metrics: Record<string, MetricStats>;
  correctness: boolean;
}

export interface Report {
  goal: Goal;
  baseline: Record<string, number>;
  candidates: Candidate[];
  pareto_front: Candidate[];
  improvement: Record<string, number>;
  classification_count: Record<string, number>;
}

export interface CandidateVisibility {
  candidate_id: string;
  stage: 'FILTERED' | 'TRUNCATED';
  count: number;
}

export interface AgentEvent {
  candidate_visibility?: CandidateVisibility;
  seq: number;
  role: string;
  type: 'status' | 'finding' | 'hypothesis' | 'candidate' | 'experiment' | 'evaluation';
  /** 流程阶段（DISCOVERING/PLANNING/BASELINING/ANALYZING/OPTIMIZING/EXPERIMENTING/EVALUATING 等）。 */
  stage?: string;
  message: string;
  at: string;
  /** 迭代轮次；0 或缺省表示不属于任何轮次阶段。 */
  round?: number;
}

export type TaskStatus =
  | 'CREATED'
  | 'DISCOVERING'
  | 'BASELINING'
  | 'ANALYZING'
  | 'PLANNING'
  | 'OPTIMIZING'
  | 'EXPERIMENTING'
  | 'EVALUATING'
  | 'ITERATING'
  | 'COMPLETED'
  | 'FAILED'
  | 'CANCELLED'
  | 'PAUSED'
  | 'WAITING_APPROVAL'
  | 'BUDGET_EXCEEDED'
  | 'ENVIRONMENT_UNSTABLE';

export interface OptimizationTask {
  object?: ObjectRef;
  task_id: string;
  program_id: string;
  program_name: string;
  status: TaskStatus;
  goal: Goal;
  baseline?: Record<string, number>;
  started_at: string;
  finished_at?: string;
  error?: string;
  hypothesis?: string;
  /** 本任务实际使用的搜索策略（grid / random / auto），重跑与续跑按它复用。 */
  search_strategy?: SearchStrategy;
  /** 本任务的优化迭代轮数（不是压测采样轮数）。 */
  rounds?: number;
  /** 本任务的模型产出量配置（每轮候选数 / 假设数区间），由后端归一化后回填。 */
  generation_limits?: GenerationLimits;
  report?: Report;
  candidates?: Candidate[];
  experiments?: Experiment[];
  events?: AgentEvent[];
}

export type CreateTaskRequest = (
  | { program_id: string; objects?: [ObjectRef] }
  | { program_id?: string; objects: [ObjectRef] }
) & {
  goal: Goal;
  /**
   * 搜索策略：
   * - `grid`   对角网格采样（第 i 个候选的每个参数都取 i/(n−1) 位置，不是全组合网格）
   * - `random` 每个参数独立均匀随机采样
   * - `auto`   未指定 / 交给「策略进化」的 ACTIVE 策略决定（无则 grid）
   *
   * 不做选择（undefined）等同于 `auto`：后端会把空值归一化为 auto，
   * 只有显式传 grid/random 才会覆盖策略进化。
   */
  search_strategy?: SearchStrategy;
  /** 优化迭代轮数（不是单候选的压测采样轮数）。不传按后端默认值。 */
  rounds?: number;
  /** 模型产出量配置：不传（或字段留 0）时后端用默认值（每轮 2~8 个候选、2~4 条假设）。 */
  generation_limits?: GenerationLimits;
};

export type SearchStrategy = 'grid' | 'random' | 'auto';

/**
 * 模型产出量配置 —— 「防模型偷懒」的可配置项。
 *
 * 语义（与后端 internal/optimizer.GenerationLimits 一一对应）：
 * - `candidates_per_round_min` 每轮模型**至少**要给出几个候选。给少了按「模型偷懒」处理：
 *   用规则采样补足到下限，并在任务事件里写明补了几个（补出来的候选照样要跑完整实验与评价）。
 * - `candidates_per_round_max` 每轮**至多**几个。它同时约束「预算 ÷ 轮数」算出的每轮目标数，
 *   模型超量返回时也会按本轮应测数截断，避免单轮把实验预算一次跑穿。
 * - `hypotheses_min` 假设数量下限。低于它时**重试一次**，仍不足则明确告知并按实际条数继续
 *   （平台不会代模型编造假设）。
 * - `hypotheses_max` 假设数量上限，超出部分截断。
 *
 * 不配置（undefined / 0）＝ 用后端默认值；下限 > 上限、负数、超出硬上限都会被后端拒绝（400）。
 */
export interface GenerationLimits {
  candidates_per_round_min?: number;
  candidates_per_round_max?: number;
  hypotheses_min?: number;
  hypotheses_max?: number;
}

/**
 * 最终方案（采纳候选）摘要，对应 GET /api/v1/tasks/{id}/final-config。
 * `config` 为可直接应用的完整参数，其余字段用于卡片展示与「为何选它」的可解释性。
 */
export interface FinalCandidate {
  task_id: string;
  candidate_id: string;
  candidate_name: string;
  /** parameter（配置优化）| source（源码优化） */
  candidate_type: string;
  /** 候选状态（ACCEPTED / APPROVED / PARETO_OPTIMAL 等） */
  status: string;
  selection_reason: string;
  /** 分指标相对基线改善率（正数 = 变好） */
  improvement: Record<string, number>;
  /** 改善率均值，无基线或指标缺失时不返回 */
  improvement_avg?: number;
  baseline: Record<string, number>;
  metrics: Record<string, number>;
  /** 是否存在可下载的源码 patch */
  has_patch: boolean;
  candidate_count: number;
  config: Record<string, unknown>;
}

export interface ModelRoleInfo {
  role: string;
  base_url: string;
  api_format: string;
  model: string;
  enabled: boolean;
}

export interface StrategyInfo {
  id: string;
  version: number;
  type: string;
  config: Record<string, unknown>;
  status: string;
}

export interface MetaIterationResult {
  history_count: number;
  strategy_type: string;
  rationale: string;
  config: Record<string, unknown>;
  shadow_passed: boolean;
  shadow_reason?: string;
  promoted: boolean;
  version: number;
  /**
   * 本轮回放中发生的降级说明（如「回放任务 X：工件未记录生效门槛，已回落当前
   * Adapter 声明 —— 本次结论的可复现保证降级为可重跑」）。已按任务号去重。
   * 有值即代表本轮的影子对比**不能**当历史复现用，必须展示给用户。
   */
  replay_notices?: string[];
}

export interface Organization {
  id: string;
  name: string;
  description?: string;
  status: string;
  created_at: string;
}

export interface User {
  id: string;
  name: string;
  email?: string;
  created_at: string;
}

export interface Membership {
  id: string;
  user_id: string;
  organization_id: string;
  role: string;
  created_at: string;
}

export type AdapterStatus = 'enabled' | 'disabled' | 'error';

export interface DomainOperationInfo {
  name: string;
  capability: string;
  label: string;
  description: string;
}

export interface ParameterSchemaInfo {
  name: string;
  type: string;
  description?: string;
  default?: unknown;
  minimum?: unknown;
  maximum?: unknown;
  enum?: string[];
  scope?: string;
  mutability?: string;
  risk?: string;
  restart_required?: boolean;
}

export interface MetricSchemaInfo {
  name: string;
  type: string;
  unit?: string;
  description?: string;
  lower_is_better?: boolean;
}

export interface RuntimeRequirementsInfo {
  supported_os?: string[];
  supported_architectures?: string[];
  tools?: string[];
  memory_mb?: number;
  cpu_cores?: number;
  disk_mb?: number;
}

export interface CompatibilityInfo {
  sdk_compatible: boolean;
  os_compatible: boolean;
  arch_compatible: boolean;
  sdk_version: string;
  runtime_sdk_version: string;
  os: string;
  architecture: string;
  isolation_level: string;
  checked_at: string;
  error?: string;
}

export interface AdapterInfo {
  adapter_id: string;
  name: string;
  type: string;
  version: string;
  sdk_version: string;
  language: string;
  capability_level: string;
  capabilities: string[];
  supported_languages: string[];
  supported_program_types: string[];
  domain_operations?: DomainOperationInfo[];
  /** 该 Adapter 声明的负载维度（新增程序时据此动态渲染矩阵表单） */
  load_dimensions?: LoadDimension[];
  parameter_schemas?: ParameterSchemaInfo[];
  metric_schemas?: MetricSchemaInfo[];
  runtime_requirements?: RuntimeRequirementsInfo;
  status: AdapterStatus | string;
  permissions: string;
  permission_manifest?: Record<string, unknown>;
  source?: 'builtin' | 'external' | string;
  artifact_uri?: string;
  error_reason?: string;
  compatibility?: CompatibilityInfo;
}

export interface RegisterAdapterRequest {
  adapter_id: string;
  artifact_uri: string;
}

export interface UploadResult {
  artifact_uri: string;
  sha256: string;
  size_bytes: number;
}

export interface AdapterFilter {
  type?: string;
  language?: string;
  status?: string;
}

export interface AuditLog {
  id: string;
  actor: string;
  action: string;
  resource: string;
  result: string;
  detail?: string;
  created_at: string;
}

export interface RoleInfo {
  role: string;
  description: string;
}

export interface ProgramVersionInfo {
  id: string;
  program_id: string;
  version_name?: string;
  source_revision?: string;
  source_hash?: string;
  adapter_version?: string;
  created_at: string;
}

export interface KnowledgeConfidence {
  level: string;
  score: number;
}

export interface KnowledgeItem {
  source?: 'EXPERIMENT' | 'ADAPTER_IMPORT' | 'MODEL_HYPOTHESIS';
  hypothesis?: string;
  expected_delta?: Record<string, number>;
  scope?: { program_id?: string; language?: string[]; domain?: string[]; runtime?: string[] };
  evidence?: { source_task_id?: string; source_experiment_ids?: string[]; artifact_ids?: string[] };
  validity?: {
    verified_versions?: string[];
    unverified_versions?: string[];
    invalid_if_missing_parameters?: string[];
  };
  knowledge_id: string;
  knowledge_type: string;
  title: string;
  description?: string;
  confidence: KnowledgeConfidence;
  status: string;
  created_at: string;
}

export interface WorkerResources {
  cpu_total: number;
  cpu_available: number;
  memory_total_mb: number;
  memory_available_mb: number;
}

export interface WorkerInfo {
  worker_id: string;
  status: string;
  resources: WorkerResources;
  capabilities: string[];
  labels: Record<string, string>;
  last_heartbeat: string;
}

export interface QuotaAllocation {
  program_id: string;
  cpu: number;
  memory_gb: number;
}

export interface ArtifactInfo {
  artifact_id: string;
  experiment_id: string;
  candidate_id: string;
  type: string;
  hash: string;
  size: number;
  storage_uri: string;
  created_at: string;
}

// ---- 认证（前端真实登录）----

export interface LoginRequest {
  username: string;
  password: string;
}

export interface AuthUser {
  id: string;
  name: string;
  role: string;
  org_id: string;
}

export interface LoginResponse {
  token: string;
  expires_at: string;
  user: AuthUser;
}

// ---- 四阶段进度（只读计划接口：无需认证，见 cmd/rsi-web/main.go 的 public 路由组）----

/**
 * ① 接入阶段的单个节点（GET /api/v1/access/plan）。
 *
 * `implemented` 只回答「这个节点有没有执行器」，与流程级的 `wired` 是两个独立维度，
 * 不可互相推导 —— 详见 {@link AccessPlanResponse.wired}。
 */
export interface AccessPlanNode {
  order: number;
  id: string;
  name: string;
  group: string;
  optional: boolean;
  /** 该节点是否已有真实执行器。 */
  implemented: boolean;
}

/** ① 接入阶段的分组汇总。 */
export interface AccessPlanGroup {
  name: string;
  count: number;
}

/** GET /api/v1/access/plan 的返回体。 */
export interface AccessPlanResponse {
  total: number;
  groups: AccessPlanGroup[];
  nodes: AccessPlanNode[];
  /**
   * 整条 ①-A 流程是否被生产路径驱动。
   *
   * `false` 表示「24 个节点执行器全部实现，但没有任何生产代码驱动这条流程」——
   * 能力齐全但流程本身没跑。UI 必须把它显示出来，否则满绿节点会形成
   * 「流程可用」的假象。
   */
  wired: boolean;
  /** `wired` 为什么是这个值（给人看的一句话，可能缺省）。 */
  wired_reason?: string;
}

/** ①-B 单个控制节点（GET /api/v1/evolution/plan）。 */
export interface EvolutionPlanNode {
  order: number;
  id: string;
  purpose: string;
}

/**
 * GET /api/v1/evolution/plan 的返回体。
 *
 * 注意：这个接口**只有节点定义**，不透出 implemented / wired，
 * 因此前端无法据此计算「进化阶段完成度」—— 只能报告「已定义 N 个控制节点」。
 * 任何把 total 当成完成度的展示都是伪造的。
 */
export interface EvolutionPlanResponse {
  total: number;
  nodes: EvolutionPlanNode[];
}

/** 单级预算层级（GET /api/v1/evolution/budget-plan）。 */
export interface EvolutionBudgetLevel {
  level: number;
  owner: string;
  scope: string;
}

/** GET /api/v1/evolution/budget-plan 的返回体（五级预算层级，静态定义）。 */
export interface EvolutionBudgetPlan {
  depth: number;
  levels: EvolutionBudgetLevel[];
}

/* ------------------------------------------------------------------ *
 * P7b Core 卫生守卫（GET /api/v1/governance/core-hygiene）
 *
 * 注意：后端与页面并行开发，字段可能暂时缺失。页面侧一律走
 * `normalizeReport()` 兜底，但兜底绝不把缺字段当成「通过」。
 * ------------------------------------------------------------------ */

/**
 * 一条违规身份。
 *
 * `fingerprint` 是违规身份的唯一键（**不含行号**），因此同一文件同一
 * 声明内的重复命中会出现多条相同 fingerprint。用作 React key 时必须
 * 拼接数组下标，不能单独用它。
 */
export interface CoreHygieneViolation {
  fingerprint: string;
  /** 仓库相对路径，`/` 分隔。 */
  path: string;
  /** `C1` | `C2` | `C3`。C1=标识符，C2=字符串，C3=注释。 */
  class: string;
  /** `starrocks` | `pulsar`（小写）。 */
  token: string;
  /** `doc` | `inside` | `after` | `header`。 */
  anchor_kind: string;
  /**
   * 最近的可命名实体（函数 / 类型 / const / spec 名；文件头注释为 `<pkg>`）。
   *
   * 注意语义比「顶层声明名」宽：命中点可能落在某个 spec 或 const 上，
   * 此处给的是向上找得到的最具体名字，不可当成函数/类型名硬解读。
   */
  anchor: string;
  /** 命中内容（明细表展示，长文本截断 + Tooltip）。 */
  text: string;
  /** 行号。仅当前运行时有，为可选。 */
  line?: number;
}

/** Core 包 → 禁止目标的一条依赖边。 */
export interface CoreHygieneEdge {
  fingerprint: string;
  from: string;
  to: string;
  /** `prod` | `test`。`prod` 表示生产代码的耦合，比测试边严重。 */
  kind: string;
  /** 路径链，例：`["internal/worker","internal/adapter/bootstrap"]`。 */
  chain: string[];
  /** 制造这条边的文件。 */
  via_files?: string[];
}

/** 当前扫描发现的依赖边。 */
export interface CoreHygieneEdgeReport {
  current: CoreHygieneEdge[];
}

/** 按目录的聚合统计（后端已按 `violations` 降序返回）。 */
export interface CoreHygienePackageStat {
  package: string;
  /**
   * **该目录下「含违规」的文件数**，不是该目录被扫描的文件数。
   *
   * 表头必须写「含违规文件」；全目录扫描文件数见 `scope_files_by_dir`。
   */
  files: number;
  violations: number;
}

/**
 * GET /api/v1/governance/core-hygiene 的返回体。
 *
 * `status` 用的是 `string` 而不是联合字面量：后端新增状态时前端必须走
 * 「未知状态 ⇒ 无法判定」分支，而不是靠类型断言把它当 PASS 处理。
 */
export interface CoreHygieneReport {
  /** `PASS` | `FAIL` | `ERROR`（前端对未知值按「无法判定」处理）。 */
  status: string;
  /** 实际扫描根（绝对路径）。 */
  root: string;
  /** 本次扫描口径指纹（16 hex），只展示前 8 位。 */
  core_dir_digest: string;
  /** 后端钉死的扫描口径指纹，用于陈述两者是否一致。 */
  scope_digest_pinned: string;
  /** 本次现扫到的 `.go` 文件数。0 ⇒ 结论无效。 */
  files_scanned: number;
  /** 全部登记目录到本次扫描文件数的映射，包含文件数为 0 的目录。 */
  scope_files_by_dir: Record<string, number>;
  /** 本次扫描耗时（毫秒），用于证明是现扫而不是缓存。 */
  duration_ms: number;
  violation_total: number;
  /** 类别到违规数的映射。 */
  by_class: Record<string, number>;
  /** 产品 token 到违规数的映射。 */
  by_token: Record<string, number>;
  by_package: CoreHygienePackageStat[];
  violations: CoreHygieneViolation[];
  dependency_edges: CoreHygieneEdgeReport;
  /** 判定错误。**非空即「无法判定」**，即使 status 是 PASS。 */
  errors: string[];
}
