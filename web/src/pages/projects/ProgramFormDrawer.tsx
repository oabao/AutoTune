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
  Row,
  Select,
  Space,
  Tag,
  Typography,
} from 'antd';
import { MinusCircleOutlined, PlusOutlined } from '@ant-design/icons';
import type {
  AdapterInfo,
  BuildSpec,
  EnvironmentKind,
  EnvironmentNetwork,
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

/** docker 环境的默认资源限制（与后端默认值保持一致）。 */
const DEFAULT_DOCKER_WORKDIR = '/rsi/work';
const DEFAULT_CPU_LIMIT = 4;
const DEFAULT_MEM_LIMIT_MB = 4096;
const DEFAULT_BUILD_TIMEOUT_SECONDS = 1800;

/** 未隔离提示文案（固定文案，便于前端展示与测试断言）。 */
export const ENV_NOT_ISOLATED_TEXT = '压测客户端与被测程序在同一环境，可能因资源竞争导致测试数据失真。建议将 client 配置为独立环境。';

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

/**
 * 表单值 → 提交请求体。
 *
 * @param values    抽屉表单值
 * @param programId 编辑态的程序 ID（表单里的 ID 为只读展示）
 */
export function toUpsertRequest(values: ProgramFormValues, programId?: string): UpsertProgramRequest {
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
    const body = toUpsertRequest(formValues, program?.id);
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
