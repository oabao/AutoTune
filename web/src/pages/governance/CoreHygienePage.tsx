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
  CoreHygieneViolation,
} from '../../api/types';
import PageLoading from '../../components/PageLoading';
import {
  decideVerdict,
  fmtInt,
  kpiCounts,
  normalizeReport,
  scopeDigestLabel,
  unknownVerdict,
} from './coreHygieneVerdict';
import type { Verdict, VerdictDetail } from './coreHygieneVerdict';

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
 * 2. 响应归一化 / 判定
 *
 * 全部搬到 `./coreHygieneVerdict.ts` 这个**无 JSX、无 React 依赖**的纯模块里，
 * 目的是让 `web/tests/coreHygieneVerdict.test.ts` 能真正 import 并执行它们
 * （判定逻辑埋在页面组件里就只能靠人眼看，改坏了没人拦）。
 *
 * ⚠️ 铁律（与原处一致，别在页面里重写一份）：兜底只允许把「缺失」降级成
 *    「无法判定」，**不允许**把缺失降级成 PASS。
 * ================================================================== */

/* ================================================================== *
 * 3. 判定（「不能假通过」的唯一实现点）
 *
 * 实现见 coreHygieneVerdict.decideVerdict()。页面只负责渲染。
 * ================================================================== */

/* ================================================================== *
 * 4. 小工具
 * ================================================================== */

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
      return unknownVerdict('响应不是合法报告对象，或缺少判定必需字段（不得当作零违规）');
    }
    return decideVerdict({
      rawStatus: report.status,
      errors: report.errors,
      filesScanned: report.files_scanned,
      violationTotal: report.violation_total,
      // 明细条数必须一起送进判定：只查 violation_total > 0 会漏掉
      // 「汇总 0 条 + 明细 1 条」这种自相矛盾却判绿的报告。
      violationListCount: report.violations.length,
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

  const scopeDirs = Object.keys(report.scope_files_by_dir);
  // KPI 三个数字「能不能当真实结果展示」的决策全在 kpiCounts 里（纯函数，被 tests 覆盖），
  // 页面只负责把 null 渲染成「—」。不要在这里重写 `x > 0 ? x : null` 这类判断。
  const shown = kpiCounts({
    verdict: verdict.verdict,
    filesScanned: report.files_scanned,
    violationTotal: report.violation_total,
    edgesCurrentCount: edges.current.length,
    scopeDirCount: scopeDirs.length,
  });
  // 计数何时可信：只有「确实扫到文件」+「判定给出可信结论（PASS / FAIL）」。
  // INVALID（后端状态与数字矛盾）与 UNKNOWN 都不算 —— 那两种情况下
  // 数字只能说明「后端报了这些数」，证明不了真实零，展示成 0 就是假绿。
  const countsScanned = shown.violations !== null;
  const countsInconsistent = verdict.verdict === 'INVALID';
  /** 计数不可用时的统一说明：矛盾响应说「矛盾」，其余说「未完成」。 */
  const countFootnote = countsInconsistent
    ? '后端状态与数字矛盾，计数不可信'
    : '判定未完成 —— 计数不可用';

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
            <Space direction="vertical" size={4} style={{ width: '100%' }}>
              {/* 矛盾的那两个数字照实留在告警条里：KPI 会把它们显示成「—」，
                  但「究竟是哪两个数打架」必须在这里看得到。 */}
              <Text style={{ ...MONO, fontSize: 12 }}>{verdict.reason}</Text>
              <Text style={{ fontSize: 12 }}>
                这是<b>后端契约违约</b>：PASS 要求违规 0 条且依赖边 0 条；FAIL 要求至少一项非零；
                违规汇总还必须等于明细条数。请查后端判定分支，不要在前端加兼容逻辑把它「修绿」。
              </Text>
            </Space>
          }
        />
      )}

      {/* ⑤ KPI 行：四张卡，全部回答真 0 还是没跑。 */}
      <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
        <Col flex="1 1 180px">
          <KpiCard
            title="当前违规"
            value={shown.violations}
            tone={accent(verdict.verdict)}
            footnote={
              countsScanned
                ? `当前扫描违规 ${fmtInt(report.violation_total)} 条`
                : countFootnote
            }
          />
        </Col>
        <Col flex="1 1 180px">
          <KpiCard
            title="依赖边"
            value={shown.edges}
            tone={accent(verdict.verdict)}
            footnote={
              countsScanned
                ? `当前依赖边 ${fmtInt(edges.current.length)} 条`
                : countsInconsistent
                  ? '后端状态与数字矛盾，计数不可信'
                  : '未取得可信扫描结果 —— 空列表不能当作零依赖边'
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
            // 报告没带 scope_files_by_dir 时显示「—」：拿不到口径映射 ≠ 登记目录为空。
            value={shown.dirs}
            tone="#e6edf7"
            footnote={
              scopeDirs.length > 0
                ? '本次报告返回的登记目录数，逐目录文件数见扫描口径 Scope'
                : '未取得口径映射（报告未返回 scope_files_by_dir），不是「登记为空」'
            }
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
              // 这里的空是「结果不可用」而不是「没有」。
              // 注意：不能说「一定在 scanDeps 之前中止」—— 依赖边扫描可能**跑完之后**
              // 才失败（例如口径校验 / 汇总阶段报错），那样 current 同样是 [] 或残缺。
              // `[]` 本身也区分不了「没扫」和「扫了为零」，只能说明这一步没产出可信结果。
              <div style={{ padding: '12px 0' }}>
                <Text style={{ color: COLOR.grayRed }}>依赖边结果不可用</Text>
                <br />
                <Text type="secondary">
                  判定未完成或依赖边扫描失败（也可能是本次扫到 0 个文件）。
                  空列表不代表「Core 没有耦合具体 Adapter」，只代表没有可信的依赖边结果。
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
          // 只陈述两个指纹是否一致这个后端事实：不一致时到底判了什么，
          // 由判定链（StatusBanner / INVALID 告警条）回答，这里不越权下结论。
          <Tag>{scopeDigestLabel(report.core_dir_digest, report.scope_digest_pinned)}</Tag>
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
