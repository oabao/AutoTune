import { useMemo, useState } from 'react';
import type { CSSProperties, ReactNode } from 'react';
import {
  Alert,
  Button,
  Card,
  Col,
  Descriptions,
  Input,
  Progress,
  Row,
  Select,
  Space,
  Statistic,
  Table,
  Tag,
  Tooltip,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import {
  CheckCircleFilled,
  CloseCircleFilled,
  ExclamationCircleFilled,
  ReloadOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { api, ApiError } from '../../api/client';
import type {
  CoreHygieneEdge,
  CoreHygienePackageStat,
  CoreHygieneReport,
  CoreHygieneViolation,
} from '../../api/types';
import PageLoading from '../../components/PageLoading';

const { Text, Paragraph } = Typography;

/* ================================================================== *
 * 1. 常量与配色
 * ================================================================== */

const COLOR = {
  green: '#22c55e',
  red: '#ef4444',
  /** 「无法判定」用的灰红：比 FAIL 的红更沉，避免两种红被混读。 */
  grayRed: '#f87171',
  blue: '#3b82f6',
  /** 蓝系第二档：给需要「同族不同档」的第二个分类用（灰已被「无数据」占用）。 */
  blueLight: '#60a5fa',
  purple: '#a78bfa',
  gray: '#64748b',
  border: '#1a2540',
  panel: 'rgba(13,20,34,0.72)',
} as const;

/** 违规三类。顺序即明细表的默认排序（C1 最严重）。 */
const CLASS_ORDER: string[] = ['C1', 'C2', 'C3'];

/**
 * 违规三类的**分类**元数据。
 *
 * 颜色纪律（规格 §6.3.3）：
 *  - 状态色（绿 / 红 / 灰红）只归**判定**，以及「直接决定判定的输入」使用；
 *  - 分类只能用蓝 / 紫两个色系，且 **灰不可用** —— 灰色在本页已约定为
 *    「零 / 未扫描 / 没有数据」（见计数为 0 的排版），拿它当分类色会把
 *    「有值」读成「无数据」；
 *  - 因此 C1 = 紫、C2 = 蓝、C3 = 蓝系第二档（同族不同档）。
 *
 * C1 的「最严重」**靠排序在前 + 标签文字 + hint 说明承载，不靠颜色**：
 * 严重度是分类维度而不是判定，用红只会和「有新债」的红混淆。
 * 后来者若想把 C1 改回红，请先读这三行。
 */
const CLASS_META: Record<string, { label: string; hint: string; color: string }> = {
  C1: {
    label: 'C1 标识符',
    hint: '类型 / 函数 / 字段名里出现产品名；声明与每一处引用都计入',
    color: COLOR.purple,
  },
  C2: {
    label: 'C2 字符串',
    hint: '字符串字面量与 struct tag 里出现产品名',
    color: COLOR.blue,
  },
  C3: {
    label: 'C3 注释',
    hint: '注释文本里出现产品名；逐 *ast.Comment 判定，不按注释组牵连',
    // 不能用灰：灰色在本页已约定为「零 / 未扫描 / 没有数据」，
    // 一条灰进度条会被读成「这一类没数据」而不是「这一类有这么多条」。
    // 用蓝系第二档与 C2 同族不同档，三类仍可辨。
    color: COLOR.blueLight,
  },
};

/** 分类 → antd Tag 色（同样只允许 蓝 / 紫 / 灰，不许借用状态色）。 */
const CLASS_TAG_COLOR: Record<string, string> = { C1: 'purple', C2: 'blue', C3: 'default' };

/** 产品 → antd Tag 色（与 by_token 的进度条同色，纯分类）。 */
const TOKEN_TAG_COLOR: Record<string, string> = { starrocks: 'blue', pulsar: 'purple' };

const TOKEN_ORDER: string[] = ['starrocks', 'pulsar'];

const TOKEN_META: Record<string, { label: string; color: string }> = {
  starrocks: { label: 'StarRocks', color: COLOR.blue },
  pulsar: { label: 'Pulsar', color: COLOR.purple },
};

const ANCHOR_LABEL: Record<string, string> = {
  doc: 'doc 文档注释',
  inside: 'inside 声明体内',
  after: 'after 声明之后',
  header: 'header 文件头',
};

const EDGE_KIND_META: Record<string, { label: string; hint: string }> = {
  prod: {
    label: 'prod 生产',
    hint: '生产代码 import 了禁止目标 —— 立即 FAIL，无豁免',
  },
  test: {
    label: 'test 测试',
    hint: '测试代码 import 了禁止目标 —— 仍计入当前依赖边',
  },
};

/** 面板统一外观：与同目录页面同色系，略加玻璃质感（不引图表库）。 */
const PANEL_STYLE: CSSProperties = {
  background: COLOR.panel,
  border: `1px solid ${COLOR.border}`,
  backdropFilter: 'blur(6px)',
};

const MONO: CSSProperties = {
  fontFamily: "'SF Mono', 'JetBrains Mono', 'Fira Code', Menlo, Consolas, monospace",
  fontVariantNumeric: 'tabular-nums',
};

const CARD_BODY: CSSProperties = { padding: 16 };

/* ================================================================== *
 * 2. 响应归一化（后端并行开发，字段可能暂时缺失 / 类型漂移）
 *
 * ⚠️ 铁律：兜底只允许把「缺失」降级成「空 / 0」，**不允许**把缺失
 *    降级成 PASS。所有兜底结果最终都要过 decideVerdict()，而
 *    decideVerdict 对 0 文件、未知 status、errors 非空一律判 UNKNOWN。
 * ================================================================== */

function asString(value: unknown, fallback = ''): string {
  return typeof value === 'string' ? value : fallback;
}

function asNumber(value: unknown, fallback = 0): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

function asNumberMap(value: unknown): Record<string, number> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return {};
  const out: Record<string, number> = {};
  for (const [k, v] of Object.entries(value as Record<string, unknown>)) {
    if (typeof v === 'number' && Number.isFinite(v)) out[k] = v;
  }
  return out;
}

function asStringArray(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  return value.filter((item): item is string => typeof item === 'string');
}

function normalizeViolation(raw: unknown): CoreHygieneViolation {
  const r = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>;
  const line = typeof r['line'] === 'number' && Number.isFinite(r['line']) ? r['line'] : undefined;
  const out: CoreHygieneViolation = {
    fingerprint: asString(r['fingerprint']),
    path: asString(r['path'], '(未知文件)'),
    class: asString(r['class'], '?'),
    token: asString(r['token'], '?'),
    anchor_kind: asString(r['anchor_kind'], '?'),
    anchor: asString(r['anchor']),
    text: asString(r['text']),
  };
  if (line !== undefined) out.line = line;
  return out;
}

function normalizeEdge(raw: unknown): CoreHygieneEdge {
  const r = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>;
  return {
    fingerprint: asString(r['fingerprint']),
    from: asString(r['from'], '(未知来源)'),
    to: asString(r['to'], '(未知目标)'),
    kind: asString(r['kind'], '?'),
    chain: asStringArray(r['chain']),
    via_files: asStringArray(r['via_files']),
  };
}

function normalizePackageStat(raw: unknown): CoreHygienePackageStat {
  const r = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>;
  return {
    package: asString(r['package'], '(未知目录)'),
    files: asNumber(r['files']),
    violations: asNumber(r['violations']),
  };
}

/**
 * 把任意响应收敛成 CoreHygieneReport。
 *
 * 返回 `null` 表示「响应不是合法报告对象，或判定必需字段缺失 / 类型错误」。
 * 调用方必须把这种情况当「无法判定」，而不是当「零违规」。
 */
function normalizeReport(raw: unknown): CoreHygieneReport | null {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null;
  const r = raw as Record<string, unknown>;
  const edgesRaw = (r['dependency_edges'] && typeof r['dependency_edges'] === 'object'
    ? r['dependency_edges']
    : {}) as Record<string, unknown>;

  // 判定必需字段缺失或类型错误时必须整份拒绝，不能静默降级成 0 / '' / [] 后判 PASS。
  if (typeof r['status'] !== 'string' || r['status'].trim() === '') return null;
  if (typeof r['files_scanned'] !== 'number' || !Number.isFinite(r['files_scanned'])) return null;
  if (typeof r['violation_total'] !== 'number' || !Number.isFinite(r['violation_total'])) return null;
  if (!Array.isArray(edgesRaw['current'])) return null;

  return {
    status: r['status'],
    root: asString(r['root']),
    core_dir_digest: asString(r['core_dir_digest']),
    scope_digest_pinned: asString(r['scope_digest_pinned']),
    files_scanned: asNumber(r['files_scanned']),
    scope_files_by_dir: asNumberMap(r['scope_files_by_dir']),
    duration_ms: asNumber(r['duration_ms']),
    violation_total: asNumber(r['violation_total']),
    by_class: asNumberMap(r['by_class']),
    by_token: asNumberMap(r['by_token']),
    by_package: Array.isArray(r['by_package']) ? r['by_package'].map(normalizePackageStat) : [],
    violations: Array.isArray(r['violations']) ? r['violations'].map(normalizeViolation) : [],
    dependency_edges: {
      current: Array.isArray(edgesRaw['current']) ? edgesRaw['current'].map(normalizeEdge) : [],
    },
    errors: asStringArray(r['errors']),
  };
}

/* ================================================================== *
 * 3. 判定（「不能假通过」的唯一实现点）
 * ================================================================== */

/**
 * 前端判定状态（四取值）：绿只属于零违规、零依赖边的 PASS；
 * FAIL 与 INVALID 用红；证据不足用灰红。
 * INVALID 表示后端契约违约，必须查后端，不得在前端兼容成绿色。
 */
export type Verdict = 'PASS' | 'FAIL' | 'INVALID' | 'UNKNOWN';

export interface VerdictDetail {
  verdict: Verdict;
  /** 徽章文案。**必须带数字**，禁止只写「通过」二字（原则见上）。 */
  headline: string;
  /** 判定理由（给运维看的一句话）。 */
  reason: string;
  /** 后端状态与自身数字互相矛盾（INVALID 专属，触发独立告警条）。 */
  inconsistent: boolean;
}

export interface VerdictInput {
  rawStatus: string;
  errors: string[];
  filesScanned: number;
  violationTotal: number;
  edgesCurrentCount: number;
}

/** 唯一的 UNKNOWN 构造器，保证 `reason` 永远非空（否则徽章会只剩四个字）。 */
function unknownVerdict(reason: string, inconsistent = false): VerdictDetail {
  return {
    verdict: 'UNKNOWN',
    headline: '无法判定（不是通过）',
    reason: reason || '后端未给出原因',
    inconsistent,
  };
}

/** 四态判定。判决顺序不可调换；① 在渲染层短路。 */
export function decideVerdict(i: VerdictInput): VerdictDetail {
  const raw = i.rawStatus.trim().toUpperCase();

  // ② errors 非空 ⇒ 无法判定。即使后端回了 PASS 也必须压掉。
  if (i.errors.length > 0) {
    return unknownVerdict(
      `后端返回 ${i.errors.length} 条错误，本次判定无效：${i.errors[0] ?? ''}`,
      raw === 'PASS',
    );
  }

  // ③ 扫到 0 个文件 ⇒ 结论无效。
  if (i.filesScanned <= 0) {
    return unknownVerdict(`扫描到 ${i.filesScanned} 个 .go 文件，结论无效`, raw === 'PASS');
  }

  // ④ PASS 必须是绝对零，否则就是后端契约违约。
  if (raw === 'PASS') {
    if (i.violationTotal > 0 || i.edgesCurrentCount > 0) {
      return {
        verdict: 'INVALID',
        headline: `无效：后端契约违约（违规 ${fmtInt(i.violationTotal)} 条 · 依赖边 ${fmtInt(i.edgesCurrentCount)} 条）`,
        reason: `后端返回 PASS，但违规 ${fmtInt(i.violationTotal)} 条、依赖边 ${fmtInt(i.edgesCurrentCount)} 条；PASS 要求两者均为 0，需查后端判定分支`,
        inconsistent: true,
      };
    }
    return {
      verdict: 'PASS',
      headline: '通过：Core 目录零产品名（0 条违规 · 0 条依赖边）',
      reason: `PASS、无错误、扫描文件 ${fmtInt(i.filesScanned)} 个、违规 0 条、依赖边 0 条`,
      inconsistent: false,
    };
  }

  // ⑤ FAIL 必须能拿出非零证据，否则就是后端契约违约。
  if (raw === 'FAIL') {
    if (i.violationTotal === 0 && i.edgesCurrentCount === 0) {
      return {
        verdict: 'INVALID',
        headline: '无效：后端契约违约（违规 0 条 · 依赖边 0 条）',
        reason: '后端返回 FAIL，但违规 0 条、依赖边 0 条；FAIL 要求至少一项非零，需查后端判定分支',
        inconsistent: true,
      };
    }
    const parts: string[] = [];
    if (i.violationTotal > 0) parts.push(`${fmtInt(i.violationTotal)} 条违规`);
    if (i.edgesCurrentCount > 0) parts.push(`${fmtInt(i.edgesCurrentCount)} 条依赖边`);
    return {
      verdict: 'FAIL',
      headline: `不通过：${parts.join(' / ')}`,
      reason: `当前违规 ${fmtInt(i.violationTotal)} 条、依赖边 ${fmtInt(i.edgesCurrentCount)} 条；绝对零判据未满足，必须修代码`,
      inconsistent: false,
    };
  }

  // ⑥ 其它 status ⇒ UNKNOWN。
  if (raw === 'ERROR') {
    return unknownVerdict('后端判定为 ERROR，未能给出可用结论');
  }
  return unknownVerdict(
    raw ? `后端状态 "${i.rawStatus}" 不是 PASS / FAIL / ERROR 之一` : '响应里没有 status 字段',
  );
}

/* ================================================================== *
 * 4. 小工具
 * ================================================================== */

function fmtInt(v: number): string {
  return v.toLocaleString('en-US');
}

/** 状态色：绿只属于 PASS，红属于 FAIL / INVALID，灰红属于 UNKNOWN。 */
function accent(verdict: Verdict): string {
  if (verdict === 'PASS') return COLOR.green;
  if (verdict === 'FAIL' || verdict === 'INVALID') return COLOR.red;
  return COLOR.grayRed;
}

/** 各判定态的品牌色（横幅边框 / 徽章 / 图标共用一套，避免三处走偏）。 */
const VERDICT_TONE: Record<Verdict, { color: string; border: string }> = {
  PASS: { color: COLOR.green, border: 'rgba(34,197,94,0.45)' },
  FAIL: { color: COLOR.red, border: 'rgba(239,68,68,0.45)' },
  INVALID: { color: COLOR.red, border: 'rgba(239,68,68,0.45)' },
  UNKNOWN: { color: COLOR.grayRed, border: 'rgba(248,113,113,0.45)' },
};

function classLabel(c: string): string {
  return CLASS_META[c]?.label ?? c;
}

function tokenLabel(t: string): string {
  return TOKEN_META[t]?.label ?? t;
}

/* ================================================================== *
 * 5. 展示型子组件
 * ================================================================== */

/** 状态横幅：四态徽章 + 耗时 + 扫描根 + 本次拉取时间。 */
function StatusBanner({
  detail,
  durationMs,
  root,
  fetchedAt,
}: {
  detail: VerdictDetail;
  durationMs: number | null;
  root: string;
  fetchedAt: number;
}) {
  const tone = VERDICT_TONE[detail.verdict];
  const icon =
    detail.verdict === 'PASS' ? (
      <CheckCircleFilled style={{ color: tone.color, fontSize: 20 }} />
    ) : detail.verdict === 'FAIL' ? (
      <CloseCircleFilled style={{ color: tone.color, fontSize: 20 }} />
    ) : (
      <ExclamationCircleFilled style={{ color: tone.color, fontSize: 20 }} />
    );

  return (
    <Card
      style={{ ...PANEL_STYLE, marginBottom: 16, borderColor: tone.border }}
      styles={{ body: CARD_BODY }}
    >
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 16,
          flexWrap: 'wrap',
        }}
      >
        <Space size={12} align="start">
          {icon}
          <div>
            <div
              style={{
                fontSize: 17,
                fontWeight: 700,
                letterSpacing: 0.4,
                color: tone.color,
              }}
            >
              {detail.headline}
            </div>
            <Text type="secondary" style={{ fontSize: 12 }}>
              {detail.reason}
            </Text>
          </div>
        </Space>
        <Space direction="vertical" size={2} align="end">
          <Text style={{ ...MONO, fontSize: 12, color: '#93a3bd' }}>
            耗时 {durationMs === null ? '—' : `${fmtInt(durationMs)}ms`}（每次请求现扫，无缓存）
          </Text>
          <Text style={{ ...MONO, fontSize: 11, color: '#64748b' }} ellipsis={{ tooltip: root }}>
            扫描根 {root || '(后端未返回 root)'}
          </Text>
          <Text style={{ ...MONO, fontSize: 11, color: '#64748b' }}>
            本页数据拉取于 {fetchedAt > 0 ? new Date(fetchedAt).toLocaleString() : '—'}
          </Text>
        </Space>
      </div>
    </Card>
  );
}

/** KPI 小卡。`tone` 只影响数值颜色，不影响判定（判定只在 decideVerdict）。 */
function KpiCard({
  title,
  value,
  suffix,
  tone,
  footnote,
}: {
  title: string;
  value: number | null;
  suffix?: string;
  tone?: string;
  footnote?: ReactNode;
}) {
  return (
    <Card style={PANEL_STYLE} styles={{ body: { padding: '14px 16px' } }}>
      <Statistic
        title={<span style={{ fontSize: 12, color: '#93a3bd' }}>{title}</span>}
        value={value === null ? '—' : value}
        suffix={suffix}
        valueStyle={{
          fontSize: 24,
          fontWeight: 600,
          fontVariantNumeric: 'tabular-nums',
          color: tone ?? '#e6edf7',
        }}
      />
      {footnote && (
        <div style={{ marginTop: 6, fontSize: 11, color: '#64748b', lineHeight: 1.5 }}>
          {footnote}
        </div>
      )}
    </Card>
  );
}

/** 单条分布行（by_class / by_token 共用）。 */
function BreakdownRow({
  label,
  hint,
  count,
  total,
  color,
}: {
  label: string;
  hint?: string;
  /** `null` = 判定未完成或未扫描到文件，显示「—」而不是 0。 */
  count: number | null;
  total: number;
  color: string;
}) {
  const percent = count !== null && total > 0 ? Math.round((count / total) * 1000) / 10 : 0;
  return (
    <div style={{ marginBottom: 12 }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8 }}>
        <Tooltip title={hint}>
          <Text style={{ fontSize: 12 }}>{label}</Text>
        </Tooltip>
        <Text style={{ ...MONO, fontSize: 12, color: '#93a3bd' }}>
          {count === null ? '—' : fmtInt(count)}
          {count !== null && total > 0 && <span style={{ color: '#64748b' }}> · {percent}%</span>}
        </Text>
      </div>
      <Progress
        percent={percent}
        showInfo={false}
        size="small"
        strokeColor={color}
        trailColor="rgba(255,255,255,0.06)"
        style={{ margin: 0 }}
      />
    </div>
  );
}

/* ================================================================== *
 * 6. 页面
 * ================================================================== */

export default function CoreHygienePage() {
  const [classFilter, setClassFilter] = useState<string>('');
  const [keyword, setKeyword] = useState<string>('');

  const { data, isLoading, isFetching, isError, error, refetch, dataUpdatedAt } = useQuery({
    queryKey: ['core-hygiene'],
    queryFn: () => api.getCoreHygiene(),
    // 不自动重试：失败必须立刻可见。自动重试只会延长「到底通没通过」的未知期，
    // 而这段时间里任何绿色都是假的。重试交给用户按按钮。
    retry: false,
    refetchOnWindowFocus: false,
  });

  const report = useMemo(() => normalizeReport(data), [data]);

  const verdict = useMemo<VerdictDetail>(() => {
    if (!report) {
      return {
        verdict: 'UNKNOWN',
        headline: '无法判定（不是通过）',
        reason: '响应不是合法报告对象，或缺少判定必需字段（不得当作零违规）',
        inconsistent: false,
      };
    }
    return decideVerdict({
      rawStatus: report.status,
      errors: report.errors,
      filesScanned: report.files_scanned,
      violationTotal: report.violation_total,
      edgesCurrentCount: report.dependency_edges.current.length,
    });
  }, [report]);

  // ---- 明细表：筛选 + 排序（C1 → C2 → C3，再按文件路径、行号） ----
  const sortedViolations = useMemo<CoreHygieneViolation[]>(() => {
    if (!report) return [];
    const rank = (c: string) => {
      const idx = CLASS_ORDER.indexOf(c);
      return idx < 0 ? CLASS_ORDER.length : idx;
    };
    return [...report.violations].sort((a, b) => {
      const byClass = rank(a.class) - rank(b.class);
      if (byClass !== 0) return byClass;
      if (a.path !== b.path) return a.path < b.path ? -1 : 1;
      return (a.line ?? 0) - (b.line ?? 0);
    });
  }, [report]);

  const filteredViolations = useMemo<CoreHygieneViolation[]>(() => {
    const kw = keyword.trim().toLowerCase();
    return sortedViolations.filter((v) => {
      if (classFilter && v.class !== classFilter) return false;
      if (!kw) return true;
      return (
        v.path.toLowerCase().includes(kw) ||
        v.anchor.toLowerCase().includes(kw) ||
        v.text.toLowerCase().includes(kw) ||
        v.token.toLowerCase().includes(kw)
      );
    });
  }, [sortedViolations, classFilter, keyword]);

  const sortedPackages = useMemo<CoreHygienePackageStat[]>(() => {
    if (!report) return [];
    return [...report.by_package].sort((a, b) => b.violations - a.violations || b.files - a.files);
  }, [report]);

  const classTotal = useMemo(() => {
    if (!report) return 0;
    return CLASS_ORDER.reduce((sum, c) => sum + (report.by_class[c] ?? 0), 0);
  }, [report]);

  const tokenTotal = useMemo(() => {
    if (!report) return 0;
    return TOKEN_ORDER.reduce((sum, t) => sum + (report.by_token[t] ?? 0), 0);
  }, [report]);

  // ---- 表格列 ----
  const violationColumns: ColumnsType<CoreHygieneViolation> = [
    {
      title: '文件',
      dataIndex: 'path',
      width: 300,
      render: (p: string) => (
        <Tooltip title={p}>
          <Text style={{ ...MONO, fontSize: 12 }} ellipsis>
            {p}
          </Text>
        </Tooltip>
      ),
    },
    {
      title: '行',
      dataIndex: 'line',
      width: 64,
      align: 'right',
      render: (l: number | undefined) =>
        l === undefined ? (
          <Tooltip title="后端未返回该条目的行号">
            <Text type="secondary">-</Text>
          </Tooltip>
        ) : (
          <Text style={{ ...MONO, fontSize: 12 }}>{l}</Text>
        ),
    },
    {
      title: '类别',
      dataIndex: 'class',
      width: 108,
      render: (c: string) => (
        <Tooltip title={CLASS_META[c]?.hint}>
          <Tag color={CLASS_TAG_COLOR[c] ?? 'default'}>{classLabel(c)}</Tag>
        </Tooltip>
      ),
    },
    {
      title: '产品',
      dataIndex: 'token',
      width: 104,
      render: (t: string) => (
        <Tag color={TOKEN_TAG_COLOR[t] ?? 'default'}>
          {tokenLabel(t)}
        </Tag>
      ),
    },
    {
      title: '所属位置',
      dataIndex: 'anchor_kind',
      width: 210,
      render: (_: string, r: CoreHygieneViolation) => (
        <div style={{ lineHeight: 1.5 }}>
          <Text type="secondary" style={{ fontSize: 11 }}>
            {ANCHOR_LABEL[r.anchor_kind] ?? r.anchor_kind}
          </Text>
          <Tooltip title={`最近的可命名实体：${r.anchor || '<pkg>'}`}>
            <div
              style={{
                ...MONO,
                fontSize: 12,
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
                maxWidth: 190,
              }}
            >
              {r.anchor || '<pkg>'}
            </div>
          </Tooltip>
        </div>
      ),
    },
    {
      title: '命中内容',
      dataIndex: 'text',
      render: (t: string) => (
        <Tooltip
          title={<span style={{ ...MONO, whiteSpace: 'pre-wrap', fontSize: 11 }}>{t}</span>}
        >
          <div
            style={{
              ...MONO,
              fontSize: 12,
              color: '#93a3bd',
              maxWidth: 460,
              overflow: 'hidden',
              textOverflow: 'ellipsis',
              whiteSpace: 'nowrap',
            }}
          >
            {t || '-'}
          </div>
        </Tooltip>
      ),
    },
  ];

  const packageColumns: ColumnsType<CoreHygienePackageStat> = [
    {
      title: '目录',
      dataIndex: 'package',
      render: (p: string) => <Text style={{ ...MONO, fontSize: 12 }}>{p}</Text>,
    },
    {
      title: '含违规文件',
      dataIndex: 'files',
      width: 130,
      align: 'right',
      render: (n: number) => <Text style={MONO}>{fmtInt(n)}</Text>,
    },
    {
      title: '违规数',
      dataIndex: 'violations',
      width: 130,
      align: 'right',
      defaultSortOrder: 'descend',
      sorter: (a: CoreHygienePackageStat, b: CoreHygienePackageStat) => a.violations - b.violations,
      render: (n: number) => (
        <Text style={{ ...MONO, fontWeight: 600, color: n > 0 ? '#e6edf7' : COLOR.gray }}>
          {fmtInt(n)}
        </Text>
      ),
    },
  ];

  const edgeColumns: ColumnsType<CoreHygieneEdge> = [
    {
      title: 'From（Core 包）',
      dataIndex: 'from',
      width: 240,
      render: (v: string) => <Text style={{ ...MONO, fontSize: 12 }}>{v}</Text>,
    },
    {
      title: 'To（禁止目标）',
      dataIndex: 'to',
      width: 280,
      render: (v: string) => <Text style={{ ...MONO, fontSize: 12 }}>{v}</Text>,
    },
    {
      title: '类型',
      dataIndex: 'kind',
      width: 110,
      render: (k: string) => {
        const meta = EDGE_KIND_META[k];
        return (
          <Tooltip title={meta?.hint}>
            {/* prod 用红是规格 §6 明确要求的严重度信号（生产耦合）；test 用中性灰。 */}
            <Tag color={k === 'prod' ? 'red' : 'default'}>{meta?.label ?? k}</Tag>
          </Tooltip>
        );
      },
    },
    {
      title: '路径链',
      dataIndex: 'chain',
      render: (chain: string[]) => (
        <Tooltip title={chain.join(' → ')}>
          <Text style={{ ...MONO, fontSize: 12 }} ellipsis>
            {chain.length > 0 ? chain.join(' → ') : '-'}
          </Text>
        </Tooltip>
      ),
    },
    {
      title: '制造文件',
      dataIndex: 'via_files',
      width: 150,
      render: (files: string[] | undefined) => {
        const list = files ?? [];
        if (list.length === 0) {
          return (
            <Tooltip title="后端未返回制造文件">
              <Text type="secondary" style={{ fontSize: 12 }}>
                -
              </Text>
            </Tooltip>
          );
        }
        return (
          <Tooltip
            title={
              <span style={{ ...MONO, whiteSpace: 'pre-wrap', fontSize: 11 }}>
                {list.join('\n')}
              </span>
            }
          >
            <Text style={{ ...MONO, fontSize: 12 }}>
              {list.length} 个文件
            </Text>
          </Tooltip>
        );
      },
    },
  ];

  const loading = isLoading;

  const header = (
    <div
      style={{
        display: 'flex',
        justifyContent: 'space-between',
        alignItems: 'flex-start',
        gap: 16,
        flexWrap: 'wrap',
      }}
    >
      <div>
        <h2 className="page-title">Core 卫生 Core Hygiene</h2>
        <p className="page-subtitle">
          `internal/` 下的 Core 目录不得出现具体产品名（positioning §10.1 / §10.2）。当前违规与禁止
          依赖边必须同时为零；任何信息不足一律判「无法判定」，不判通过。
        </p>
      </div>
      <Button
        icon={<ReloadOutlined />}
        onClick={() => void refetch()}
        loading={isFetching && !isLoading}
      >
        重新扫描
      </Button>
    </div>
  );

  /* ---- 加载中：只有骨架 + 明确文案，不显示任何数字/绿色（§6.3） ---- */
  if (loading) {
    return (
      <div className="page">
        {header}
        <Card style={PANEL_STYLE} styles={{ body: CARD_BODY }}>
          <PageLoading tip="正在扫描 Core 目录…（每次请求现扫，不使用缓存）" />
        </Card>
      </div>
    );
  }

  /* ---- 兜底失败态：连「报告对象」都拿不到时才会有界面上这条 ----
   *
   * 正常情况下 ERROR 也是带着完整 Report 回来的（`request(..., {acceptErrorBody:true})`），
   * 会走上面的正常渲染路径、由 decideVerdict 判成「无法判定」并逐条列 errors。
   * 走到这里的只剩三种真·异常：403 无权限、路由没挂载（404）、网络断/gin 空体。
   * 三种都不许出现任何统计数字 —— 没有报告就没有数字，编一个出来就是假通过。 */
  if (isError || !report) {
    const apiErr = error instanceof ApiError ? error : null;
    const status = apiErr?.status ?? 0;
    const message = isError ? (error?.message ?? '请求失败') : '响应不是合法的报告对象';

    const headline =
      status === 403
        ? '无法判定（无权限）'
        : status === 404
          ? '无法判定（后端未提供该端点）'
          : '无法判定（请求失败，不是通过）';

    const hint =
      status === 403
        ? '当前账号缺少 view 权限，请联系管理员分配后再看。没有权限 ≠ Core 是干净的。'
        : status === 404
          ? '该路由未挂载 —— 可能是版本落后或部署未包含 P7a。能力缺失同样不是「通过」。'
          : status >= 500 || status === 0
            ? '未拿到可解析的报告体：扫描失败 / 网关空响应 / 网络中断。一律按「无法判定」处理。'
            : '响应体不是可解析的报告对象，无法据此判定。';

    return (
      <div className="page">
        {header}
        <Alert
          type="error"
          showIcon
          message={headline}
          description={
            <Space direction="vertical" size={4} style={{ width: '100%' }}>
              <Text style={{ fontSize: 12 }}>{message}</Text>
              <Text type="secondary" style={{ fontSize: 12 }}>
                {hint}
              </Text>
            </Space>
          }
          action={
            <Button size="small" danger onClick={() => void refetch()}>
              重试
            </Button>
          }
        />
      </div>
    );
  }

  const edges = report.dependency_edges;
  // 0 文件不是「零违规」；所有依赖扫描结果的展示都必须先回答是否真扫过。
  const nothingToCompare = report.files_scanned <= 0;

  // 判定已完成且确有扫描文件时，违规与依赖边的 0 / 非零计数才是真实扫描结果。
  // FAIL / INVALID 的非零证据必须照实显示；UNKNOWN 才显示「—」。
  const countsScanned =
    report.files_scanned > 0 &&
    (verdict.verdict === 'PASS' || verdict.verdict === 'FAIL' || verdict.verdict === 'INVALID');
  const violationCountForDisplay = countsScanned ? report.violation_total : null;

  return (
    <div className="page">
      {header}

      {/* ① StatusBanner */}
      <StatusBanner
        detail={verdict}
        durationMs={report.duration_ms}
        root={report.root}
        fetchedAt={dataUpdatedAt}
      />

      {/* ② 错误清单：非空时必须有独立红条（判定已被压成 UNKNOWN） */}
      {report.errors.length > 0 && (
        <Alert
          type="error"
          showIcon
          style={{ marginBottom: 16 }}
          message={`判定过程中出现 ${report.errors.length} 条错误 —— 结论无效`}
          description={
            <ul style={{ margin: 0, paddingLeft: 18, fontSize: 12 }}>
              {report.errors.map((e, idx) => (
                <li key={`${idx}-${e}`}>
                  <Text style={{ ...MONO, fontSize: 12 }}>{e}</Text>
                </li>
              ))}
            </ul>
          }
        />
      )}

      {/* ③ 0 文件：独立红条，防止「扫描结果为空」被读成「零违规」 */}
      {nothingToCompare && (
        <Alert
          type="error"
          showIcon
          style={{ marginBottom: 16 }}
          message="扫描到 0 个文件，结论无效"
          description={
            <Text style={{ fontSize: 12 }}>
              可能是 Core 目录被删 / RSI_CORE_HYGIENE_ROOT 指错 / 后端未挂载扫描。空扫描永远不等于零违规。
            </Text>
          }
        />
      )}

      {/* ④ 状态与数字矛盾：后端契约违约，独立红条。 */}
      {verdict.inconsistent && (
        <Alert
          type="error"
          showIcon
          style={{ marginBottom: 16 }}
          message="无效：后端状态与扫描数字矛盾"
          description={
            <Text style={{ fontSize: 12 }}>
              这是<b>后端契约违约</b>：PASS 要求违规 0 条且依赖边 0 条；FAIL 要求至少一项非零。
              请查后端判定分支，不要在前端加兼容逻辑把它「修绿」。
            </Text>
          }
        />
      )}

      {/* ⑤ KPI 行：四张卡，全部回答真 0 还是没跑。 */}
      <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
        <Col flex="1 1 180px">
          <KpiCard
            title="当前违规"
            value={violationCountForDisplay}
            tone={accent(verdict.verdict)}
            footnote={
              countsScanned
                ? `当前扫描违规 ${fmtInt(report.violation_total)} 条`
                : '判定未完成 —— 计数不可用'
            }
          />
        </Col>
        <Col flex="1 1 180px">
          <KpiCard
            title="依赖边"
            value={countsScanned ? edges.current.length : null}
            tone={accent(verdict.verdict)}
            footnote={
              countsScanned
                ? `当前依赖边 ${fmtInt(edges.current.length)} 条`
                : '未扫描 —— 不能把空列表当作零依赖边'
            }
          />
        </Col>
        <Col flex="1 1 180px">
          <KpiCard
            title="扫描文件"
            value={report.files_scanned}
            tone={nothingToCompare ? accent('UNKNOWN') : '#e6edf7'}
            footnote={nothingToCompare ? '0 个文件 ⇒ 结论无效' : '本次现扫 .go 文件数'}
          />
        </Col>
        <Col flex="1 1 180px">
          <KpiCard
            title="登记目录"
            value={Object.keys(report.scope_files_by_dir).length}
            tone="#e6edf7"
            footnote="本次报告返回的登记目录数，逐目录文件数见扫描口径 Scope"
          />
        </Col>
      </Row>

      {/* ⑥ 分布：按类别 + 按产品 */}
      <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
        <Col xs={24} lg={12}>
          <Card
            title={<span style={{ fontSize: 13 }}>按类别分布 by_class</span>}
            style={PANEL_STYLE}
            styles={{ body: CARD_BODY }}
          >
            {CLASS_ORDER.map((c) => (
              <BreakdownRow
                key={c}
                label={CLASS_META[c]?.label ?? c}
                hint={CLASS_META[c]?.hint}
                count={countsScanned ? (report.by_class[c] ?? 0) : null}
                total={classTotal}
                color={CLASS_META[c]?.color ?? COLOR.gray}
              />
            ))}
            <Text type="secondary" style={{ fontSize: 11 }}>
              {countsScanned
                ? `三类合计 ${fmtInt(classTotal)} 条（C1 最严重：改名成本在引用侧）`
                : '判定未完成，计数不可用（不是 0 条）'}
            </Text>
          </Card>
        </Col>
        <Col xs={24} lg={12}>
          <Card
            title={<span style={{ fontSize: 13 }}>按产品分布 by_token</span>}
            style={PANEL_STYLE}
            styles={{ body: CARD_BODY }}
          >
            {TOKEN_ORDER.map((t) => (
              <BreakdownRow
                key={t}
                label={TOKEN_META[t]?.label ?? t}
                hint={`词表命中 token "${t}"（小写，ToLower 后 Contains 匹配，不做词边界）`}
                count={countsScanned ? (report.by_token[t] ?? 0) : null}
                total={tokenTotal}
                color={TOKEN_META[t]?.color ?? COLOR.gray}
              />
            ))}
            <Text type="secondary" style={{ fontSize: 11 }}>
              {countsScanned
                ? `合计 ${fmtInt(tokenTotal)} 条 · 同一节点同时含两个产品名时按 token 各计 1 条`
                : '判定未完成，计数不可用（不是 0 条）'}
            </Text>
          </Card>
        </Col>
      </Row>

      {/* ⑧ 违规明细 */}
      <Card
        style={{ ...PANEL_STYLE, marginBottom: 16 }}
        styles={{ body: CARD_BODY }}
        title={
          <Space size={12} wrap>
            <span style={{ fontSize: 13 }}>违规明细</span>
            <Text type="secondary" style={{ fontSize: 12 }}>
              {nothingToCompare
                ? '未扫描到文件 —— 无明细可列（0 ≠ 零违规）'
                : !countsScanned
                  ? '判定未完成 —— 明细不可用（不是 0 条）'
                  : keyword.trim() || classFilter
                    ? `筛选出 ${fmtInt(filteredViolations.length)} / ${fmtInt(sortedViolations.length)} 条`
                    : `${fmtInt(sortedViolations.length)} 条`}
            </Text>
          </Space>
        }
        extra={
          <Space wrap>
            <Select
              size="small"
              value={classFilter}
              onChange={setClassFilter}
              style={{ width: 130 }}
              options={[
                { value: '', label: '全部类别' },
                ...CLASS_ORDER.map((c) => ({ value: c, label: classLabel(c) })),
              ]}
            />
            <Input
              size="small"
              allowClear
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              placeholder="搜文件 / 声明 / 命中内容"
              prefix={<SearchOutlined style={{ color: '#64748b' }} />}
              style={{ width: 220 }}
            />
          </Space>
        }
      >
        <Table<CoreHygieneViolation>
          rowKey={(row, index) => `${row.fingerprint || 'nofp'}#${index ?? 0}`}
          columns={violationColumns}
          dataSource={filteredViolations}
          size="small"
          pagination={{ pageSize: 15, showSizeChanger: true, pageSizeOptions: [15, 50, 100] }}
          scroll={{ x: 1080 }}
          locale={{
            emptyText: (
              <div style={{ padding: '12px 0' }}>
                {sortedViolations.length === 0 ? (
                  verdict.verdict === 'PASS' ? (
                    <Text style={{ color: COLOR.green }}>
                      Core 目录零违规 —— 这是目标状态
                    </Text>
                  ) : (
                    <Text type="secondary">
                      没有条目 ≠ 通过{report.errors.length > 0 ? '（当前存在判定错误）' : ''}
                    </Text>
                  )
                ) : (
                  <Text type="secondary">没有符合筛选条件的条目（清空筛选可看全部）</Text>
                )}
              </div>
            ),
          }}
        />
      </Card>

      {/* ⑨ 按目录 */}
      <Card
        title={<span style={{ fontSize: 13 }}>按目录分布 by_package</span>}
        style={{ ...PANEL_STYLE, marginBottom: 16 }}
        styles={{ body: CARD_BODY }}
        extra={
          <Text type="secondary" style={{ fontSize: 12 }}>
            「含违规文件」= 该目录下有违规的文件数（不是目录规模）· 按违规数降序
          </Text>
        }
      >
        <Table<CoreHygienePackageStat>
          rowKey="package"
          columns={packageColumns}
          dataSource={sortedPackages}
          size="small"
          pagination={false}
          locale={{ emptyText: '本次没有按目录聚合数据（可能是扫描未产出或响应字段缺失）' }}
        />
      </Card>

      {/* ⑩ 依赖边 */}
      <Card
        title={
          <Space size={12} wrap>
            <span style={{ fontSize: 13 }}>依赖边 Core → 禁止目标</span>
            <Text type="secondary" style={{ fontSize: 12 }}>
              {countsScanned ? `${fmtInt(edges.current.length)} 条` : '未扫描'} ·{' '}
              <Text style={{ color: COLOR.red, fontSize: 12 }}>prod 生产边更严重</Text>
            </Text>
          </Space>
        }
        style={{ ...PANEL_STYLE, marginBottom: 16 }}
        styles={{ body: CARD_BODY }}
      >
        <Paragraph type="secondary" style={{ fontSize: 11, marginTop: 0 }}>
          文本守卫抓不到这里：制造依赖边的文件可能一个产品名都没写（只 import 了 jsadapter）。
          测试边只从本包测试文件起步、不跨包传递，否则边数会被虚增。
        </Paragraph>
        <Table<CoreHygieneEdge>
          rowKey={(row, index) => `${row.fingerprint || 'noedge'}#${index ?? 0}`}
          columns={edgeColumns}
          dataSource={edges.current}
          size="small"
          pagination={{ pageSize: 10, hideOnSinglePage: true }}
          scroll={{ x: 1020 }}
          locale={{
            emptyText: !countsScanned ? (
              // 判定在 scanDeps 之前中止：这里的空是「没测」而不是「没有」
              <div style={{ padding: '12px 0' }}>
                <Text style={{ color: COLOR.grayRed }}>依赖边未扫描</Text>
                <br />
                <Text type="secondary">
                  本次判定在依赖边扫描（scanDeps）之前中止，或扫描文件数为 0。
                  空列表不代表「Core 没有耦合具体 Adapter」，只代表这一步没跑。
                </Text>
              </div>
            ) : verdict.verdict === 'PASS' ? (
              <Text style={{ color: COLOR.green }}>
                Core 生产代码对禁止目标零依赖边 —— P1f 完成后的目标状态
              </Text>
            ) : (
              <Text type="secondary">本次扫描未发现依赖边。</Text>
            ),
          }}
        />
      </Card>

      {/* ⑪ ScopeCard：只陈述扫描口径与后端事实，不借用状态色。 */}
      <Card
        title={<span style={{ fontSize: 13 }}>扫描口径 Scope</span>}
        style={PANEL_STYLE}
        styles={{ body: CARD_BODY }}
        extra={
          <Tag>
            {!report.core_dir_digest || !report.scope_digest_pinned
              ? '—（后端未返回口径）'
              : report.core_dir_digest === report.scope_digest_pinned
                ? '与钉死口径一致'
                : '与钉死口径不一致（本次已判 ERROR）'}
          </Tag>
        }
      >
        <Descriptions column={{ xs: 1, md: 2 }} size="small" bordered>
          <Descriptions.Item label="本次口径指纹（前 8 位）">
            <Tooltip title={report.core_dir_digest || '（未返回）'}>
              <Text style={{ ...MONO, fontSize: 12 }}>
                {report.core_dir_digest ? report.core_dir_digest.slice(0, 8) : '-'}
              </Text>
            </Tooltip>
          </Descriptions.Item>
          <Descriptions.Item label="钉死口径指纹（前 8 位）">
            <Tooltip title={report.scope_digest_pinned || '（未返回）'}>
              <Text style={{ ...MONO, fontSize: 12 }}>
                {report.scope_digest_pinned ? report.scope_digest_pinned.slice(0, 8) : '-'}
              </Text>
            </Tooltip>
          </Descriptions.Item>
        </Descriptions>
        <div style={{ marginTop: 16 }}>
          <Text style={{ fontSize: 12, color: '#93a3bd' }}>登记目录 → 本次扫描 .go 文件数</Text>
          <ul style={{ margin: '8px 0 0', paddingLeft: 20, columns: '2 220px' }}>
            {Object.keys(report.scope_files_by_dir)
              .sort()
              .map((dir) => (
                <li key={dir} style={{ ...MONO, fontSize: 12, marginBottom: 6, breakInside: 'avoid' }}>
                  <Text style={MONO}>{dir}</Text>
                  <Text type="secondary"> → </Text>
                  {report.scope_files_by_dir[dir] === 0 ? (
                    <Tooltip title="目录空壳或本次未扫到 .go 文件；后端应判 ERROR">
                      <Text style={{ color: COLOR.gray }}>0 —— 目录空壳 / 未扫到 .go</Text>
                    </Tooltip>
                  ) : (
                    <Text style={MONO}>{fmtInt(report.scope_files_by_dir[dir])}</Text>
                  )}
                </li>
              ))}
          </ul>
          {Object.keys(report.scope_files_by_dir).length === 0 && (
            <Text type="secondary">未返回登记目录清单，不能据此确认扫描范围。</Text>
          )}
        </div>
        <Paragraph type="secondary" style={{ fontSize: 11, margin: '12px 0 0' }}>
          口径指纹是 checkedPackages + checkedFlatDirs 的 sha256 前 16 位，不是仓库内容摘要。
          删除或移动登记目录会让指纹不符并判 ERROR；指纹不含行号。
        </Paragraph>
      </Card>
    </div>
  );
}
