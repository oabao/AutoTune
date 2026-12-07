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
  SafetyCertificateFilled,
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
  orange: '#f59e0b',
  blue: '#3b82f6',
  /** 蓝系第二档：给需要「同族不同档」的第二个分类用（灰已被「无数据」占用）。 */
  blueLight: '#60a5fa',
  /** 「守卫通过」（有存量、无新增）专用的信息色：既不冒充绿，也不落入红。 */
  cyan: '#22d3ee',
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
 *  - 状态色（绿 / 青 / 橙 / 红 / 灰红）只归**判定**，以及「直接决定判定的输入」使用；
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

const EDGE_KIND_META: Record<string, { label: string; color: string; hint: string }> = {
  prod: {
    label: 'prod 生产',
    color: COLOR.red,
    hint: '生产代码 import 了禁止目标 —— 立即 FAIL，无豁免',
  },
  test: {
    label: 'test 测试',
    color: COLOR.orange,
    hint: '测试代码 import 了禁止目标 —— P1 的迁移目标，仍计入基线',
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

function asBool(value: unknown, fallback = false): boolean {
  return typeof value === 'boolean' ? value : fallback;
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
 * 返回 `null` 表示「响应不是对象」—— 调用方必须把这种情况当「无法判定」，
 * 而不是当「零违规」。
 */
function normalizeReport(raw: unknown): CoreHygieneReport | null {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null;
  const r = raw as Record<string, unknown>;
  const edgesRaw = (r['dependency_edges'] && typeof r['dependency_edges'] === 'object'
    ? r['dependency_edges']
    : {}) as Record<string, unknown>;

  return {
    status: asString(r['status']),
    root: asString(r['root']),
    baseline_path: asString(r['baseline_path']),
    baseline_present: asBool(r['baseline_present']),
    baseline_schema_version: asNumber(r['baseline_schema_version']),
    baseline_generated_at: asString(r['baseline_generated_at']),
    baseline_violation_total: asNumber(r['baseline_violation_total']),
    baseline_edge_total: asNumber(r['baseline_edge_total']),
    core_dir_digest: asString(r['core_dir_digest']),
    files_scanned: asNumber(r['files_scanned']),
    duration_ms: asNumber(r['duration_ms']),
    violation_total: asNumber(r['violation_total']),
    by_class: asNumberMap(r['by_class']),
    by_token: asNumberMap(r['by_token']),
    by_package: Array.isArray(r['by_package']) ? r['by_package'].map(normalizePackageStat) : [],
    violations: Array.isArray(r['violations']) ? r['violations'].map(normalizeViolation) : [],
    added: Array.isArray(r['added']) ? r['added'].map(normalizeViolation) : [],
    removed: Array.isArray(r['removed']) ? r['removed'].map(normalizeViolation) : [],
    dependency_edges: {
      current: Array.isArray(edgesRaw['current']) ? edgesRaw['current'].map(normalizeEdge) : [],
      added: Array.isArray(edgesRaw['added']) ? edgesRaw['added'].map(normalizeEdge) : [],
      removed: Array.isArray(edgesRaw['removed']) ? edgesRaw['removed'].map(normalizeEdge) : [],
    },
    errors: asStringArray(r['errors']),
  };
}

/* ================================================================== *
 * 3. 判定（「不能假通过」的唯一实现点）
 * ================================================================== */

/**
 * 前端判定状态（架构师 §6.3.1，六取值）。
 *
 * **绿色（`PASS`）只有一条路径能到达**：
 *
 *   PASS   绿   status=PASS ∧ errors 空 ∧ files_scanned>0 ∧ violation_total===0 ∧ 无增量
 *   BASELINE_OK 青  同上但 violation_total>0（基线覆盖内、无新增债）
 *   INVALID 红  PASS 却带增量；或 FAIL 却拿不出增量（后端契约违约）
 *   FAIL_ADDED 红  FAIL ∧ added 非空（两者都非空也走这档）
 *   FAIL_PENDING 橙  FAIL ∧ added 空 ∧ removed 非空（忘了扣账，不是新债）
 *   UNKNOWN 灰红  ERROR / errors 非空 / 0 文件 / 未知 status / 连报告体都没有
 *
 * 为什么必须把「通过」拆两档：一个「通过」同时可能指「零违规」和「没变坏」，
 * 压在一个绿里必然二选一地失真。绿只回答「干净没干净」，青回答「有没有变坏」。
 *
 * 为什么 INVALID 是红而不是灰：它意味着**后端违约**（P②：PASS ⇒ 增量全空；
 * P③：FAIL ⇒ 增量至少一侧非空，由 `TestVerdictCoreHygieneContractForFrontend` 钉住）。
 * 它亮了要查后端判定分支，不是改前端 —— 别在这里加兼容逻辑把它「修绿」。
 *
 * 取值名与规格 §6.3.1 **逐字相同**，且**不设别名** —— 一个状态只有一个名字。
 * （本项目已因「两套名字各自演化」出过事故，别再引入对照表。）
 */
export type Verdict = 'PASS' | 'BASELINE_OK' | 'INVALID' | 'FAIL_ADDED' | 'FAIL_PENDING' | 'UNKNOWN';

export interface VerdictDetail {
  verdict: Verdict;
  /** 徽章文案。**必须带数字**，禁止只写「通过」二字（原则见上）。 */
  headline: string;
  /** 判定理由（给运维看的一句话）。 */
  reason: string;
  /** 后端状态与自身数字互相矛盾（INVALID 专属，触发独立的黄色告警条）。 */
  inconsistent: boolean;
}

export interface VerdictInput {
  rawStatus: string;
  errors: string[];
  filesScanned: number;
  violationTotal: number;
  violationListCount: number;
  addedCount: number;
  removedCount: number;
  edgeAddedCount: number;
  edgeRemovedCount: number;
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

/**
 * 六态判定。**判决顺序不可调换**（§6.3.1，顺序错一个就破功）：
 *
 *   ① 连报告体都拿不到 → UNKNOWN（在渲染层短路，见 CoreHygienePage 的 isError 分支）
 *   ② errors 非空       → UNKNOWN   ← 必须在 ④ 之前，否则 errors 非空的 PASS 会先变青
 *   ③ files_scanned<=0  → UNKNOWN
 *   ④ PASS：增量非空 → INVALID；violation_total===0 → PASS；否则 → BASELINE_OK
 *   ⑤ FAIL：added 非空 → FAIL_ADDED；removed 非空 → FAIL_PENDING；否则 → INVALID
 *   ⑥ 未知 status       → UNKNOWN
 */
export function decideVerdict(i: VerdictInput): VerdictDetail {
  const raw = i.rawStatus.trim().toUpperCase();

  // ② errors 非空 ⇒ 无法判定。**即使后端回了 PASS 也必须压掉**（双保险）。
  //    reason 取后端写的人话（「基线缺失：…」/「口径已变更」/「扫描到 0 个文件」）。
  if (i.errors.length > 0) {
    return unknownVerdict(
      `后端返回 ${i.errors.length} 条错误，本次判定无效：${i.errors[0] ?? ''}`,
      raw === 'PASS',
    );
  }

  // ③ 扫到 0 个文件 ⇒ 结论无效（删目录 / 传错 root 都能造出这种「假绿」）。
  if (i.filesScanned <= 0) {
    return unknownVerdict('扫描到 0 个 .go 文件，结论无效', raw === 'PASS');
  }

  // 增量（含依赖边）先算出来：PASS 带增量是违约，FAIL 靠它分 RED 两档。
  const deltas: string[] = [];
  if (i.addedCount > 0) deltas.push(`违规 added ${i.addedCount} 条`);
  if (i.removedCount > 0) deltas.push(`违规 removed ${i.removedCount} 条`);
  if (i.edgeAddedCount > 0) deltas.push(`依赖边新增 ${i.edgeAddedCount} 条`);
  if (i.edgeRemovedCount > 0) deltas.push(`依赖边待扣 ${i.edgeRemovedCount} 条`);
  const addedTotal = i.addedCount + i.edgeAddedCount;
  const removedTotal = i.removedCount + i.edgeRemovedCount;

  // ④ status === 'PASS'
  if (raw === 'PASS') {
    // ④-a PASS 却带增量 ⇒ 违约 P②（后端保证 PASS ⇒ 增量全空）。红。
    if (deltas.length > 0) {
      return {
        verdict: 'INVALID',
        headline: '无效：状态与增量矛盾',
        reason: `后端返回 PASS，但带增量（${deltas.join('、')}）—— 违反 P②「PASS ⇒ added / removed 全空」，需查后端判定分支`,
        inconsistent: true,
      };
    }
    // ④-c 存量非零但无新增 ⇒ 青「守卫通过」（P1 期间的真实形态）。
    const existing = Math.max(i.violationTotal, i.violationListCount);
    if (existing > 0) {
      return {
        verdict: 'BASELINE_OK',
        headline: `守卫通过（基线覆盖 ${fmtInt(existing)} 条，无新增债）`,
        reason:
          '存量违规仍在基线内、本次没有新增身份。这不是「Core 已干净」—— 绿只代表已清零，本档代表没欠新债',
        inconsistent: false,
      };
    }
    // ④-b 唯一的绿色路径：零违规 + 无增量 + 能判定。
    return {
      verdict: 'PASS',
      headline: '通过：Core 目录零产品名（0 条）',
      reason: 'PASS + 无错误 + 扫描文件 > 0 + 违规为零 + 无新增：P7b 的目标状态',
      inconsistent: false,
    };
  }

  // ⑤ status === 'FAIL'
  if (raw === 'FAIL') {
    if (i.addedCount > 0 || i.edgeAddedCount > 0) {
      // added 非空即走这档；removed 同时非空也在这里（reason 里两者都列）。
      return {
        verdict: 'FAIL_ADDED',
        headline: `不通过：新增 ${fmtInt(addedTotal)} 条债`,
        reason: `${deltas.join('、')} —— 新增身份必须改代码，不能靠更新基线洗白`,
        inconsistent: false,
      };
    }
    if (i.removedCount > 0 || i.edgeRemovedCount > 0) {
      return {
        verdict: 'FAIL_PENDING',
        headline: `待扣账：已消除 ${fmtInt(removedTotal)} 条，基线未同步`,
        reason: `${deltas.join('、')} —— 代码已经改好，但基线还是旧的，需跑一次 shrink-only 更新`,
        inconsistent: false,
      };
    }
    // ⑤-c FAIL 却拿不出任何增量 ⇒ 违约 P③（FAIL ⇒ 增量至少一侧非空）。
    //      当前后端不可达，纯 defense-in-depth；亮了就是后端判定分支被改坏。
    return {
      verdict: 'INVALID',
      headline: '无效：状态与增量矛盾',
      reason:
        '后端判定 FAIL，但 added / removed（含依赖边）都为空 —— 违反 P③「FAIL ⇒ 至少一侧非空」，需查后端判定分支',
      inconsistent: true,
    };
  }

  // ⑥ 未知 status ⇒ UNKNOWN。ERROR 单独给文案，否则会出现
  //    「"ERROR" 不是 PASS / FAIL / ERROR 之一」这种自相矛盾的话。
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

function fmtTime(value: string): string {
  if (!value) return '-';
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? value : d.toLocaleString();
}

function truncate(s: string, max: number): string {
  return s.length > max ? `${s.slice(0, max)}…` : s;
}

/**
 * KPI 数值配色。
 *
 * **绿色只属于 `PASS` 那一条路径**：
 * - `BASELINE_OK`（有存量、无新增）用青色 —— 既不是绿（没干净），也不该是红（没变坏）；
 * - `FAIL_PENDING`（只差扣账）用橙，和「欠了新债」的红分开：P1 日常最容易混的两种红；
 * - 其余状态即使计数是 0 也不给绿色，否则「无法判定」页面里一串绿 0 会被读成
 *   「没问题」，那正是假通过的另一张面孔。
 */
function accent(count: number, verdict: Verdict): string {
  switch (verdict) {
    case 'PASS':
      return COLOR.green;
    case 'BASELINE_OK':
      return COLOR.cyan;
    case 'FAIL_PENDING':
      return COLOR.orange;
    case 'INVALID':
    case 'FAIL_ADDED':
    case 'UNKNOWN':
      return count > 0 ? COLOR.orange : '#e6edf7';
    default:
      return '#e6edf7';
  }
}

/** 各判定态的品牌色（横幅边框 / 徽章 / 图标共用一套，避免三处走偏）。 */
const VERDICT_TONE: Record<Verdict, { color: string; border: string }> = {
  PASS: { color: COLOR.green, border: 'rgba(34,197,94,0.45)' },
  BASELINE_OK: { color: COLOR.cyan, border: 'rgba(34,211,238,0.45)' },
  INVALID: { color: COLOR.red, border: 'rgba(239,68,68,0.45)' },
  FAIL_ADDED: { color: COLOR.red, border: 'rgba(239,68,68,0.45)' },
  FAIL_PENDING: { color: COLOR.orange, border: 'rgba(245,158,11,0.45)' },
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

/** 状态横幅：五态徽章 + 耗时 + 扫描根 + 本次拉取时间。 */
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
    ) : detail.verdict === 'BASELINE_OK' ? (
      <SafetyCertificateFilled style={{ color: tone.color, fontSize: 20 }} />
    ) : detail.verdict === 'FAIL_ADDED' ? (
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
  /** `null` = 该项根本没被计算（未扫描到文件），显示「—」而不是 0。 */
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

/** 违规条目的紧凑列表（added / removed 的 Alert 里用）。 */
function ViolationChips({ items }: { items: CoreHygieneViolation[] }) {
  const shown = items.slice(0, 12);
  return (
    <Space direction="vertical" size={4} style={{ width: '100%' }}>
      {shown.map((v, idx) => (
        <div key={`${v.fingerprint}-${idx}`} style={{ fontSize: 12, lineHeight: 1.6 }}>
          <Tag color={CLASS_TAG_COLOR[v.class] ?? 'default'}>
            {v.class}
          </Tag>
          <Tag>{tokenLabel(v.token)}</Tag>
          <Text style={{ ...MONO, fontSize: 12 }}>{v.path}</Text>
          {v.line !== undefined && <Text type="secondary"> :{v.line}</Text>}
          <Text type="secondary" style={{ ...MONO, fontSize: 11 }}>
            {' '}
            [{v.anchor_kind}/{v.anchor || '<pkg>'}]
          </Text>
          <Tooltip title={v.text}>
            <Text type="secondary" style={{ fontSize: 11 }}>
              {' '}
              {truncate(v.text, 90)}
            </Text>
          </Tooltip>
        </div>
      ))}
      {items.length > shown.length && (
        <Text type="secondary" style={{ fontSize: 11 }}>
          …另有 {items.length - shown.length} 条，见下方明细表
        </Text>
      )}
    </Space>
  );
}

/** 依赖边条目的紧凑列表（added / removed 的 Alert 里用）。 */
function EdgeChips({ items }: { items: CoreHygieneEdge[] }) {
  return (
    <Space direction="vertical" size={4} style={{ width: '100%' }}>
      {items.map((e, idx) => (
        <div key={`${e.fingerprint}-${idx}`} style={{ fontSize: 12 }}>
          <Tag color={e.kind === 'prod' ? 'red' : 'default'}>{e.kind}</Tag>
          <Text style={{ ...MONO, fontSize: 12 }}>
            {e.from} → {e.to}
          </Text>
        </div>
      ))}
    </Space>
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
        reason: '响应不是合法的报告对象（后端可能未挂载该路由）',
        inconsistent: false,
      };
    }
    return decideVerdict({
      rawStatus: report.status,
      errors: report.errors,
      filesScanned: report.files_scanned,
      violationTotal: report.violation_total,
      violationListCount: report.violations.length,
      addedCount: report.added.length,
      removedCount: report.removed.length,
      edgeAddedCount: report.dependency_edges.added.length,
      edgeRemovedCount: report.dependency_edges.removed.length,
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
          <Tooltip title="基线条目不含行号（行号会漂移，故不进指纹也不进基线）">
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
            <Tooltip title="基线条目不记录制造文件（via_files 会漂移，故不进基线）">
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
          `internal/` 下的 Core 目录不得出现具体产品名（positioning §10.1 / §10.2）。违规身份按
          多重集比对基线，指纹不含行号；任何信息不足一律判「无法判定」，不判通过。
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
  // 一个文件都没扫到时，所有计数都是「未知」而不是 0 —— 把缺失渲染成 0
  // 就等于给出了一个没算过的结论（架构师点名的坑）。
  const nothingToCompare = report.files_scanned <= 0;
  const kpi = (n: number): number | null => (nothingToCompare ? null : n);

  /**
   * 依赖边这一列「0」是否可信。
   *
   * 后端 `check.go` 的顺序是 scan(:261) → LoadBaseline(:284) → scanDeps(:303)。
   * 判定在 LoadBaseline 就中止时（基线缺失等），**scanDeps 根本没跑**，响应里
   * `dependency_edges.current` 恒为空 —— 那个 0 不是「没有耦合」，是「没测」。
   * 而此刻 `violations` 是真的 473 条（scan 已跑完），两者绝不能同档显示。
   *
   * 注意：`newReport()` 已把 `EdgeReport` 初始化成空切片，所以 ERROR 态序列化出来是
   * `[]` 而**不是 `null`** —— 数据层上「扫出 0」与「没扫」完全同形、无法区分。
   * 正因为数据层分不了，这里的判定代理由**必需**（不是可选保险）：
   *   `FAIL_*` 要求存在增量 ⇒ 基线必已读成功；`PASS` / `BASELINE_OK` 同样要求基线读成功；
   *   而 LoadBaseline 在 scanDeps 之前 ⇒ 凡是判定值不属于 UNKNOWN / INVALID，
   *   scanDeps 必然已执行，此时显示的 0 是真 0。
   *   反向（真为 0 却因判定值属 UNKNOWN 显示「—」）是保守错误：只会让人多看一眼，
   *   不会给出假清洁信号。
   *
   * 判据：只有「跑完了的判定」（PASS / BASELINE_OK / FAIL_ADDED / FAIL_PENDING）
   * 才允许把 0 当成真 0；UNKNOWN / INVALID 下 0 一律显示「—」。
   * 反之，只要 current 非空就证明 scanDeps 跑过，照实显示。
   *
   * 通用纪律（§6.4）：任何「为 0」的展示都必须能回答「真扫出 0，还是这一步没跑」，
   * 答不上来就显示「—」。
   */
  const edgesScanned =
    edges.current.length > 0 ||
    verdict.verdict === 'PASS' ||
    verdict.verdict === 'BASELINE_OK' ||
    verdict.verdict === 'FAIL_ADDED' ||
    verdict.verdict === 'FAIL_PENDING';
  const violationCountForDisplay = report.violation_total;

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

      {/* ④ 状态与明细矛盾（后端回了 PASS 却带 added/removed） */}
      {verdict.inconsistent && (
        <Alert
          type="warning"
          showIcon
          style={{ marginBottom: 16 }}
          message="无效：后端状态与增量明细矛盾"
          description={
            <Text style={{ fontSize: 12 }}>
              面板以明细为准（status 只能当提示）。这不是 UI 问题，是<b>后端契约违约</b>：
              违反 P②（PASS ⇒ added / removed 含依赖边全空）或 P③（FAIL ⇒ 增量至少一侧非空），
              两者由后端测试 TestVerdictCoreHygieneContractForFrontend 钉住。
              请把这条反馈给后端 —— 不要在前端加兼容逻辑把它「修绿」。
            </Text>
          }
        />
      )}

      {/* ⑤ KPI 行 */}
      <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
        <Col flex="1 1 180px">
          <KpiCard
            title="当前违规"
            value={kpi(violationCountForDisplay)}
            tone={accent(violationCountForDisplay, verdict.verdict)}
            footnote={
              <>
                {report.baseline_present ? (
                  <>
                    基线 {fmtInt(report.baseline_violation_total)} 条 ·{' '}
                    <Text
                      style={{
                        color:
                          verdict.verdict === 'PASS'
                            ? COLOR.green
                            : violationCountForDisplay > report.baseline_violation_total
                              ? COLOR.red
                              : '#93a3bd',
                      }}
                    >
                      差值{' '}
                      {violationCountForDisplay - report.baseline_violation_total > 0 ? '+' : ''}
                      {fmtInt(violationCountForDisplay - report.baseline_violation_total)}
                    </Text>
                  </>
                ) : (
                  // 基线没读到时 baseline_violation_total 恒为 0，此时算「差值」等于
                  // 凭空造出「比基线多了 N 条新增债」—— 同一个「0 可能不是真 0」的坑。
                  <Text style={{ color: COLOR.orange }}>
                    基线缺失 —— 差值无法计算（不等于新增 {fmtInt(violationCountForDisplay)} 条）
                  </Text>
                )}
                {report.baseline_present &&
                  violationCountForDisplay !== report.violations.length && (
                    <>
                      <br />
                      明细 {fmtInt(report.violations.length)} 条（与总数不符，请核对）
                    </>
                  )}
              </>
            }
          />
        </Col>
        <Col flex="1 1 180px">
          <KpiCard
            title="新增违规（added）"
            value={kpi(report.added.length)}
            tone={report.added.length > 0 ? COLOR.red : COLOR.gray}
            footnote={report.added.length > 0 ? '必须修掉，不能用基线洗白' : '本次没有新增身份'}
          />
        </Col>
        <Col flex="1 1 180px">
          <KpiCard
            title="待扣基线（removed）"
            value={kpi(report.removed.length)}
            tone={report.removed.length > 0 ? COLOR.orange : COLOR.gray}
            footnote={
              report.removed.length > 0 ? '已消除但基线未扣，须跑 shrink-only 更新' : '基线与现扫一致'
            }
          />
        </Col>
        <Col flex="1 1 180px">
          <KpiCard
            title="依赖边"
            value={edgesScanned ? edges.current.length : null}
            tone={accent(edges.current.length, verdict.verdict)}
            footnote={
              !edgesScanned ? (
                <Text style={{ color: COLOR.orange }}>未扫描 —— 本次判定在依赖边扫描之前中止</Text>
              ) : (
                <>
                  基线 {fmtInt(report.baseline_edge_total)} 条
                  {edges.added.length > 0 && (
                    <>
                      <br />
                      <Text style={{ color: COLOR.red }}>新增 {edges.added.length} 条</Text>
                    </>
                  )}
                  {edges.removed.length > 0 && (
                    <>
                      <br />
                      <Text style={{ color: COLOR.orange }}>待扣 {edges.removed.length} 条</Text>
                    </>
                  )}
                </>
              )
            }
          />
        </Col>
        <Col flex="1 1 180px">
          <KpiCard
            title="扫描文件"
            value={report.files_scanned}
            tone={report.files_scanned > 0 ? '#e6edf7' : COLOR.red}
            footnote={report.files_scanned > 0 ? '本次现扫 .go 文件数' : '0 个文件 ⇒ 结论无效'}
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
                count={nothingToCompare ? null : (report.by_class[c] ?? 0)}
                total={classTotal}
                color={CLASS_META[c]?.color ?? COLOR.gray}
              />
            ))}
            <Text type="secondary" style={{ fontSize: 11 }}>
              {nothingToCompare
                ? '未扫描到文件 —— 三类合计未知（不是 0 条）'
                : `三类合计 ${fmtInt(classTotal)} 条（C1 最严重：改名成本在引用侧）`}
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
                count={nothingToCompare ? null : (report.by_token[t] ?? 0)}
                total={tokenTotal}
                color={TOKEN_META[t]?.color ?? COLOR.gray}
              />
            ))}
            <Text type="secondary" style={{ fontSize: 11 }}>
              {nothingToCompare
                ? '未扫描到文件 —— 合计未知（不是 0 条）'
                : `合计 ${fmtInt(tokenTotal)} 条 · 同一节点同时含两个产品名时按 token 各计 1 条`}
            </Text>
          </Card>
        </Col>
      </Row>

      {/* ⑦ added / removed（空则整块不渲染） */}
      {(report.added.length > 0 ||
        report.removed.length > 0 ||
        edges.added.length > 0 ||
        edges.removed.length > 0) && (
        <div style={{ marginBottom: 16 }}>
          {(report.added.length > 0 || edges.added.length > 0) && (
            <Alert
              type="error"
              showIcon
              style={{ marginBottom: 12 }}
              message={`新增违规身份 ${report.added.length + edges.added.length} 条 —— 必须修掉，不能用基线洗白`}
              description={
                <Space direction="vertical" size={8} style={{ width: '100%' }}>
                  <Text style={{ fontSize: 12 }}>
                    新增身份永远要人改代码。shrink-only 基线更新遇到 added 会直接失败、一个字节都不写。
                  </Text>
                  {report.added.length > 0 && <ViolationChips items={report.added} />}
                  {edges.added.length > 0 && (
                    <>
                      <Text style={{ fontSize: 12, color: COLOR.grayRed }}>新增依赖边：</Text>
                      <EdgeChips items={edges.added} />
                    </>
                  )}
                </Space>
              }
            />
          )}
          {(report.removed.length > 0 || edges.removed.length > 0) && (
            <Alert
              type="warning"
              showIcon
              message={`已消除 ${report.removed.length + edges.removed.length} 条，但基线未扣除 —— 请跑 shrink-only 更新`}
              description={
                <Space direction="vertical" size={8} style={{ width: '100%' }}>
                  <Text style={{ fontSize: 12 }}>
                    removed 也判 FAIL：只拦新增等于允许「删旧增新」。基线是审批物，不是缓存 ——
                    命令：RSI_COREHYGIENE_UPDATE=1 go test ./internal/governance/corehygiene -run TestRegenerateBaselineShrinkOnly
                  </Text>
                  {report.removed.length > 0 && <ViolationChips items={report.removed} />}
                  {edges.removed.length > 0 && (
                    <>
                      <Text style={{ fontSize: 12, color: COLOR.orange }}>已消除依赖边：</Text>
                      <EdgeChips items={edges.removed} />
                    </>
                  )}
                </Space>
              }
            />
          )}
        </div>
      )}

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
                      Core 目录零违规 —— 这是 P7b 的目标状态
                    </Text>
                  ) : (
                    <Text type="secondary">
                      本次没有返回违规条目。「没有条目」不等于「通过」：请以顶部状态为准
                      {report.errors.length > 0 ? '（当前存在判定错误）' : ''}。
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
              {edgesScanned ? `${fmtInt(edges.current.length)} 条` : '未扫描'} ·{' '}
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
            emptyText: !edgesScanned ? (
              // 判定在 scanDeps 之前中止：这里的空是「没测」而不是「没有」
              <div style={{ padding: '12px 0' }}>
                <Text style={{ color: COLOR.orange }}>依赖边未扫描</Text>
                <br />
                <Text type="secondary">
                  本次判定在依赖边扫描（scanDeps）之前就中止了（通常是基线缺失）。
                  这一栏的 0 不代表「Core 没有耦合具体 Adapter」，只代表这一步没跑。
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

      {/* ⑪ BaselineCard */}
      <Card
        title={<span style={{ fontSize: 13 }}>基线 Baseline</span>}
        style={PANEL_STYLE}
        styles={{ body: CARD_BODY }}
        extra={
          report.baseline_present ? (
            // 事实陈述用中性色：绿已被保留给「零违规」，这里亮绿会让人问
            // 「到底横幅的青色和这个绿色哪个才是结论」。
            <Tag>基线文件存在</Tag>
          ) : (
            <Tag>基线文件缺失 ⇒ 结论必然为 ERROR</Tag>
          )
        }
      >
        <Descriptions column={{ xs: 1, md: 2 }} size="small" bordered>
          <Descriptions.Item label="基线路径">
            <Text style={{ ...MONO, fontSize: 12 }}>{report.baseline_path || '-'}</Text>
          </Descriptions.Item>
          <Descriptions.Item label="生成时间">
            <Text style={{ ...MONO, fontSize: 12 }}>{fmtTime(report.baseline_generated_at)}</Text>
          </Descriptions.Item>
          <Descriptions.Item label="schema 版本">
            <Text style={MONO}>{report.baseline_schema_version || '-'}</Text>
          </Descriptions.Item>
          <Descriptions.Item label="口径指纹（前 8 位）">
            <Tooltip title={report.core_dir_digest}>
              <Text style={{ ...MONO, fontSize: 12 }}>
                {report.core_dir_digest ? report.core_dir_digest.slice(0, 8) : '-'}
              </Text>
            </Tooltip>
          </Descriptions.Item>
          <Descriptions.Item label="基线 / 当前 违规">
            <Text style={MONO}>
              {/* 基线没读到时后端给的是 0，那不是「0 条」而是「没读到」—— 显示「—」 */}
              {report.baseline_present ? fmtInt(report.baseline_violation_total) : '—'} /{' '}
              {nothingToCompare ? '—' : fmtInt(report.violation_total)}
            </Text>
          </Descriptions.Item>
          <Descriptions.Item label="基线 / 当前 依赖边">
            <Text style={MONO}>
              {report.baseline_present ? fmtInt(report.baseline_edge_total) : '—'} /{' '}
              {edgesScanned ? fmtInt(edges.current.length) : '—'}
            </Text>
          </Descriptions.Item>
        </Descriptions>
        <Paragraph type="secondary" style={{ fontSize: 11, margin: '12px 0 0' }}>
          口径指纹是 checkedPackages + checkedFlatDirs 常量的 sha256 前 16 位。它与扫描文件数一起构成
          「口径没变」的自证：偷偷删掉一个 Core 目录会立刻让指纹不符（判 ERROR），而不是变成绿色。
          基线不含行号与制造文件 —— 它们会漂移，进了基线就只能靠无脑 regenerate，那是判定失守的开始。
        </Paragraph>
      </Card>
    </div>
  );
}
