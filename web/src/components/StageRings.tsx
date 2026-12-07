/**
 * 四阶段进度环 —— 如实回答「每个阶段做到了哪一步」。
 *
 * 为什么需要独立于 EvolutionRing：
 *   EvolutionRing 画的是**单个任务**的 10 个运行态节点，数据源是 SSE 事件流；
 *   这里画的是**平台四个阶段**的计划与接线状态，数据源是只读 plan 接口。
 *   两者语义、数据源、粒度都不同，强行复用会让 EvolutionRing 变成两个模式的缝合体。
 *
 * 诚实原则（本项目的硬规则，优先于「好看」）：
 *   1. `implemented`（节点有没有执行器）与 `wired`（流程有没有生产驱动）是**两个独立维度**。
 *      implemented=true + wired=false 表示「能力齐全但流程没跑」，绝不能用满环绿色表示。
 *   2. 拿不到进度数据时环上留空并标「—」，不用 0% 冒充（0% 会被读成「一点没做」，
 *      而事实往往是「没有这个指标」）。
 *   3. 后端没有的接口就说没有，不造数据。
 *
 * 四个阶段的真实数据情况（2026-12 实测，未做任何推测）：
 *   ① 接入  GET /api/v1/access/plan            有 24 节点 + implemented + wired
 *   ② 进化  GET /api/v1/evolution/plan         只有 6 个控制节点定义（无 implemented/wired）
 *          GET /api/v1/evolution/budget-plan    五级预算层级（静态定义，作 ② 的子项）
 *   ③ 调度  无阶段进度接口（规则分散在 hypothesis/* 与 candidate/* 共 13 个端点，均为规则描述）
 *   ④ 执行  GET /api/v1/experiment/pipeline-status 后端未注册（404）；原因是 23 节点流水线
 *          已按 N32 决策冻结隔离、不再是执行路径，故没有节点级进度可报
 *   ③④ 因此显示为「未提供」而不是编一个进度出来。
 */

import { Card, Col, Row, Space, Tag, Tooltip, Typography } from 'antd';
import type { UseQueryResult } from '@tanstack/react-query';
import { useQuery } from '@tanstack/react-query';
import { api, probeEndpoint } from '../api/client';
import type { ProbeResult } from '../api/client';
import type {
  AccessPlanResponse,
  EvolutionBudgetPlan,
  EvolutionPlanResponse,
} from '../api/types';

const { Text } = Typography;

/**
 * 阶段状态。
 *
 * 分开定义而不是用一个布尔 `done`：这些状态的运维含义完全不同，
 * 「加载失败」和「未实现」需要不同的处理动作（重试 vs 立项）。
 */
export type StageStatus =
  /** 请求进行中。 */
  | 'loading'
  /** 有进度数据，且整条流程已接线。 */
  | 'ok'
  /** 有进度数据，但流程未被生产路径驱动（implemented 齐全、wired=false）。 */
  | 'unwired'
  /** 只有结构定义，接口不透出进度/接线字段 —— 无法计算完成度。 */
  | 'declared'
  /** 后端未提供该阶段的进度接口（能力缺失，不是故障）。 */
  | 'unsupported'
  /** 接口存在但本次加载失败（可重试）。 */
  | 'error';

/** 单个阶段环的完整展示模型。 */
export interface StageDatum {
  /** 阶段序号，如 '①'。 */
  code: string;
  /** 阶段名，如 '接入'。 */
  name: string;
  status: StageStatus;
  /** 完成比分子；`null` 表示「没有可用的进度数据」，不可用 0 代替。 */
  done: number | null;
  /** 完成比分母；`null` 同上。 */
  total: number | null;
  /** 有心数据时圆心下方的小字（如「已实现」）。 */
  ratioLabel: string;
  /** 环下方一行事实描述（必须来自接口，不含推测）。 */
  headline: string;
  /** 为什么是这个状态（一句话，允许换行）。 */
  note: string;
  /** 紧凑展示的补充事实（如「控制节点 6 个」）。 */
  facts: string[];
  /** Tooltip 明细：逐条事实，供需要深究的人查看。 */
  details: string[];
}

/** 状态 → 视觉色调 / 标签。 */
const TONE: Record<StageStatus, { color: string; tagText: string; tagColor: string }> = {
  ok: { color: '#22c55e', tagText: '已接线', tagColor: 'green' },
  unwired: { color: '#f59e0b', tagText: '未接线', tagColor: 'orange' },
  declared: { color: '#60a5fa', tagText: '仅定义', tagColor: 'blue' },
  unsupported: { color: '#475569', tagText: '未提供', tagColor: 'default' },
  error: { color: '#ef4444', tagText: '加载失败', tagColor: 'red' },
  loading: { color: '#334155', tagText: '加载中', tagColor: 'default' },
};

// ---- 环的几何参数（viewBox 坐标系）----
const RING_SIZE = 128;
const RING_R = 52;
const RING_STROKE = 10;
const RING_CIRCUMFERENCE = 2 * Math.PI * RING_R;
const RING_CENTER = RING_SIZE / 2;

/** 环形进度条。 */
function ProgressRing({ datum }: { datum: StageDatum }) {
  const tone = TONE[datum.status];
  const hasRatio = datum.done !== null && datum.total !== null && datum.total > 0;
  const ratio = hasRatio ? Math.min(1, Math.max(0, (datum.done as number) / (datum.total as number))) : 0;
  const dash = RING_CIRCUMFERENCE * ratio;

  const centerTop = hasRatio ? `${datum.done as number}/${datum.total as number}` : '—';
  const centerBottom = hasRatio ? datum.ratioLabel : '无进度数据';

  return (
    <svg
      width={RING_SIZE}
      height={RING_SIZE}
      viewBox={`0 0 ${RING_SIZE} ${RING_SIZE}`}
      style={{ display: 'block' }}
      role="img"
      aria-label={`${datum.code} ${datum.name}：${centerTop}，${TONE[datum.status].tagText}`}
    >
      {/* 轨道：无数据时用虚线，视觉上就是「这里没有量化的东西」 */}
      <circle
        cx={RING_CENTER}
        cy={RING_CENTER}
        r={RING_R}
        fill="none"
        stroke="#16203a"
        strokeWidth={RING_STROKE}
        strokeDasharray={hasRatio ? undefined : '3 7'}
      />

      {/* 进度弧：没有数据就整段不画 —— 画 0% 与画 100% 都是错的 */}
      {hasRatio && (
        <circle
          cx={RING_CENTER}
          cy={RING_CENTER}
          r={RING_R}
          fill="none"
          stroke={tone.color}
          strokeWidth={RING_STROKE}
          strokeLinecap="round"
          strokeDasharray={`${dash} ${RING_CIRCUMFERENCE}`}
          transform={`rotate(-90 ${RING_CENTER} ${RING_CENTER})`}
        />
      )}

      {/* 圆心：完成比 / 占位符 */}
      <text
        x={RING_CENTER}
        y={RING_CENTER - 2}
        textAnchor="middle"
        dominantBaseline="middle"
        fontSize={hasRatio ? 21 : 26}
        fontWeight={700}
        fill={hasRatio ? tone.color : '#475569'}
      >
        {centerTop}
      </text>
      <text
        x={RING_CENTER}
        y={RING_CENTER + 20}
        textAnchor="middle"
        dominantBaseline="middle"
        fontSize={9.5}
        fill="#64748b"
      >
        {centerBottom}
      </text>
    </svg>
  );
}

/** 单个阶段卡片。 */
function StageCard({ datum }: { datum: StageDatum }) {
  const tone = TONE[datum.status];

  const detailNode = (
    <div style={{ maxWidth: 380, maxHeight: 320, overflow: 'auto', fontSize: 11.5, lineHeight: 1.7 }}>
      {datum.details.length === 0 ? (
        <div>无更多明细</div>
      ) : (
        datum.details.map((line, index) => <div key={`${datum.code}-d-${index}`}>{line}</div>)
      )}
    </div>
  );

  return (
    <Card size="small" style={{ height: '100%' }}>
      <div
        style={{
          display: 'flex',
          flexDirection: 'column',
          alignItems: 'center',
          gap: 8,
          minHeight: 234,
        }}
      >
        {/* 阶段标题：序号 + 名称 + 状态标签 */}
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, width: '100%', justifyContent: 'center' }}>
          <Text style={{ color: tone.color, fontSize: 14, fontWeight: 700 }}>{datum.code}</Text>
          <Text strong style={{ fontSize: 13.5 }}>
            {datum.name}
          </Text>
          <Tag color={tone.tagColor} style={{ marginInlineEnd: 0 }}>
            {tone.tagText}
          </Tag>
        </div>

        <Tooltip title={detailNode} placement="bottom" styles={{ root: { maxWidth: 400 } }}>
          <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 6, cursor: 'help' }}>
            <ProgressRing datum={datum} />
            <Text style={{ fontSize: 12, color: tone.color, textAlign: 'center' }}>{datum.headline}</Text>
          </div>
        </Tooltip>

        {/* 状态说明：必须解释「为什么」，否则橙色环会被当成故障 */}
        <Text
          type="secondary"
          style={{
            fontSize: 11,
            lineHeight: 1.5,
            textAlign: 'center',
            minHeight: 33,
            overflow: 'hidden',
            display: '-webkit-box',
            WebkitLineClamp: 2,
            WebkitBoxOrient: 'vertical',
            wordBreak: 'break-word',
          }}
        >
          {datum.note}
        </Text>

        {/* 补充事实 */}
        {datum.facts.length > 0 && (
          <Space direction="vertical" size={1} style={{ width: '100%' }}>
            {datum.facts.map((fact) => (
              <Text
                key={`${datum.code}-${fact}`}
                className="mono"
                type="secondary"
                style={{ fontSize: 10.5, display: 'block', textAlign: 'center' }}
              >
                {fact}
              </Text>
            ))}
          </Space>
        )}
      </div>
    </Card>
  );
}

/** ① 接入：24 节点计划 + 流程级接线状态。 */
function buildAccessStage(q: UseQueryResult<AccessPlanResponse>): StageDatum {
  const base = { code: '①', name: '接入', ratioLabel: '已实现' };

  if (q.isPending) {
    return {
      ...base,
      status: 'loading',
      done: null,
      total: null,
      headline: '读取 access/plan…',
      note: '正在加载节点计划',
      facts: [],
      details: ['GET /api/v1/access/plan'],
    };
  }

  if (q.isError) {
    return {
      ...base,
      status: 'error',
      done: null,
      total: null,
      headline: '接口加载失败',
      note: (q.error as Error)?.message || '未知错误',
      facts: [],
      details: [`GET /api/v1/access/plan 失败`, (q.error as Error)?.message || '未知错误'],
    };
  }

  const plan = q.data;
  const implemented = plan.nodes.filter((node) => node.implemented).length;
  const optionalCount = plan.nodes.filter((node) => node.optional).length;
  const unwired = !plan.wired;

  // 未接线时把「全部实现」这件事说出来，但用橙色 + 明确措辞，避免被读成「流程可用」
  const headline = unwired
    ? `已实现 ${implemented}/${plan.total} · 无生产驱动`
    : `已实现 ${implemented}/${plan.total}`;

  const note = unwired
    ? '节点执行器齐全，但没有任何生产代码驱动这条流程（wired=false）'
    : '整条接入流程已被生产路径驱动';

  return {
    ...base,
    status: unwired ? 'unwired' : 'ok',
    done: implemented,
    total: plan.total,
    headline,
    note,
    facts: [
      `分组 ${plan.groups.length} 类`,
      `可选节点 ${optionalCount} 个`,
    ],
    details: [
      `节点总数 ${plan.total}，已实现 ${implemented}`,
      `流程接线 wired = ${String(plan.wired)}`,
      plan.wired_reason ? `原因：${plan.wired_reason}` : '',
      '分组：' + plan.groups.map((g) => `${g.name} ${g.count}`).join(' · '),
      '可选节点：' +
        (plan.nodes
          .filter((node) => node.optional)
          .map((node) => node.name)
          .join('、') || '无'),
    ].filter((line) => line !== ''),
  };
}

/**
 * ② 进化：6 个控制节点 + 五级预算层级。
 *
 * evolution/plan 只给节点定义，没有 implemented / wired，
 * 所以这里**不能**算完成度 —— 用 `declared` 状态如实说「只定义了结构」。
 */
function buildEvolutionStage(
  plan: UseQueryResult<EvolutionPlanResponse>,
  budget: UseQueryResult<EvolutionBudgetPlan>,
): StageDatum {
  const base = { code: '②', name: '进化', ratioLabel: '仅定义' };

  if (plan.isPending) {
    return {
      ...base,
      status: 'loading',
      done: null,
      total: null,
      headline: '读取 evolution/plan…',
      note: '正在加载控制节点',
      facts: [],
      details: ['GET /api/v1/evolution/plan', 'GET /api/v1/evolution/budget-plan'],
    };
  }

  if (plan.isError) {
    return {
      ...base,
      status: 'error',
      done: null,
      total: null,
      headline: '接口加载失败',
      note: (plan.error as Error)?.message || '未知错误',
      facts: [],
      details: ['GET /api/v1/evolution/plan 失败', (plan.error as Error)?.message || '未知错误'],
    };
  }

  const data = plan.data;
  const facts: string[] = [`控制节点 ${data.total} 个`];
  const details: string[] = [`控制节点 ${data.total} 个（GET /api/v1/evolution/plan）`];

  for (const node of data.nodes) {
    details.push(`${node.order}. ${node.id} — ${node.purpose}`);
  }

  // 预算层级作为子项展示：它是静态层级定义，不是运行进度
  if (budget.data) {
    facts.push(`预算层级 ${budget.data.depth} 级`);
    details.push(`预算层级 ${budget.data.depth} 级（静态定义，非运行进度）：`);
    for (const level of budget.data.levels) {
      details.push(`  L${level.level} ${level.owner} — ${level.scope}`);
    }
  } else if (budget.isError) {
    facts.push('预算层级读取失败');
    details.push(`GET /api/v1/evolution/budget-plan 失败：${(budget.error as Error)?.message || '未知错误'}`);
  }

  details.push('说明：该接口只透出节点定义，不含 implemented / wired，故不计算完成度。');

  return {
    ...base,
    status: 'declared',
    done: null,
    total: data.total,
    headline: `已定义 ${data.total} 个控制节点`,
    note: '接口只给节点定义，未透出实现/接线状态 —— 无法计算完成度',
    facts,
    details,
  };
}

/**
 * ③ 调度：后端没有阶段进度接口。
 *
 * 不 probe 具体端点：这一层根本没有聚合的「阶段计划」出口。
 * 它确实有 13 个 plan 端点（hypothesis/* 5 个、candidate/* 8 个），
 * 但返回的是规则/协议描述（operations / states / rules），没有进度计数，
 * 拿它们拼一个环出来就是造假。
 */
function buildDispatchStage(): StageDatum {
  return {
    code: '③',
    name: '调度',
    status: 'unsupported',
    done: null,
    total: null,
    ratioLabel: '',
    headline: '接口未提供',
    note: '后端没有该阶段的进度接口，规则分散在 13 个 plan 端点（均为规则描述）',
    facts: ['不虚构完成度'],
    details: [
      '未提供类似 /access/plan 的阶段级进度接口。',
      '③ 层现有端点（均为规则/协议描述，不含进度计数）：',
      '  hypothesis/protocol-plan · bottleneck-plan · validation-plan · strategy-plan · evaluator-plan',
      '  candidate/identity-plan · materialization-plan · prefilter-plan · dedup-cache-plan',
      '  candidate/budget-plan · dispatcher-plan · evaluation-plan · persistence-plan',
      '结论：无法据此计算完成度，故如实显示「未提供」。',
    ],
  };
}

/**
 * ④ 执行：探测 pipeline-status 是否真的存在。
 *
 * 用 probe 而不是直接请求：需要把「后端没这个路由（404）」和
 * 「路由在但这次失败」分开显示 —— 前者是能力缺失，后者是故障。
 */
function buildExecutionStage(q: UseQueryResult<ProbeResult<unknown>>): StageDatum {
  const base = { code: '④', name: '执行', ratioLabel: '' };

  if (q.isPending) {
    return {
      ...base,
      status: 'loading',
      done: null,
      total: null,
      headline: '探测 pipeline-status…',
      note: '正在确认该接口是否存在',
      facts: [],
      details: ['GET /api/v1/experiment/pipeline-status'],
    };
  }

  const result = q.data;
  if (!result || result.status === 'error') {
    const message = result && result.status === 'error' ? result.message : (q.error as Error)?.message || '未知错误';
    return {
      ...base,
      status: 'error',
      done: null,
      total: null,
      headline: '探测失败',
      note: message,
      facts: [],
      details: ['GET /api/v1/experiment/pipeline-status 探测失败', message],
    };
  }

  if (result.status === 'not-found') {
    return {
      ...base,
      status: 'unsupported',
      done: null,
      total: null,
      headline: '接口未提供（HTTP 404）',
      note: '后端未注册该路由；N32 已废弃 23 节点作为执行路径，该层无进度可报',
      facts: ['N32：已废弃执行路径', '不虚构完成度'],
      details: [
        'GET /api/v1/experiment/pipeline-status → 404，后端路由表中没有该路径（cmd/rsi-web/main.go 未注册）。',
        '原因不是漏做：docs/design/n32-dual-execution-layer-decision.md 的结论是',
        '「选 c：废弃 23 节点作为执行路径」，把执行体物理隔离、判定规则下沉进 Runner，',
        '并明确要求「立即更正把它标为『已实现/待办』的状态记录」。',
        '所以这里不能写成「待实现」——那是 N32 已经纠正掉的旧状态。',
        '结论：④ 没有节点级进度可报，如实显示「接口未提供」。',
      ],
    };
  }

  // 接口出现了，但前端尚未适配其结构：如实说明，不猜字段
  return {
    ...base,
    status: 'declared',
    done: null,
    total: null,
    headline: '接口已存在',
    note: '返回结构尚未适配，暂不展示具体数字以避免误读',
    facts: [],
    details: ['GET /api/v1/experiment/pipeline-status 返回 200', '前端尚未适配该接口的字段结构。'],
  };
}

/**
 * 加载四个阶段的数据。
 *
 * 四条查询互相独立：任一失败只影响它自己那一个环，
 * 不会把整行变成错误页（一个接口挂了不该让用户看不到另外三个阶段）。
 */
function useStageData(): StageDatum[] {
  const access = useQuery({
    queryKey: ['stage-plan', 'access'],
    queryFn: api.getAccessPlan,
    retry: false,
    staleTime: 30_000,
  });

  const evolution = useQuery({
    queryKey: ['stage-plan', 'evolution'],
    queryFn: api.getEvolutionPlan,
    retry: false,
    staleTime: 60_000,
  });

  const budget = useQuery({
    queryKey: ['stage-plan', 'evolution-budget'],
    queryFn: api.getEvolutionBudgetPlan,
    retry: false,
    staleTime: 60_000,
  });

  const execution = useQuery<ProbeResult<unknown>>({
    queryKey: ['stage-plan', 'pipeline-status-probe'],
    queryFn: () => probeEndpoint<unknown>('/experiment/pipeline-status'),
    retry: false,
    staleTime: 60_000,
  });

  return [
    buildAccessStage(access),
    buildEvolutionStage(evolution, budget),
    buildDispatchStage(),
    buildExecutionStage(execution),
  ];
}

/** 图例：说明 ring 的四种颜色各自代表什么。 */
const LEGEND: Array<{ status: StageStatus; text: string }> = [
  { status: 'ok', text: '流程已接线' },
  { status: 'unwired', text: '已实现但未接线' },
  { status: 'declared', text: '仅结构定义' },
  { status: 'unsupported', text: '无进度接口' },
  { status: 'error', text: '加载失败' },
];

/** 四阶段进度环。 */
export interface StageRingsProps {
  /** 预留：紧凑模式（小屏/窄容器时降低高度）。 */
  compact?: boolean;
}

/**
 * 四阶段进度环：① 接入 / ② 进化 / ③ 调度 / ④ 执行。
 *
 * 自带数据加载，可在任意页面复用（总览页与任务详情页共用同一份 query 缓存）。
 */
export default function StageRings({ compact = false }: StageRingsProps) {
  const stages = useStageData();

  return (
    <div>
      <Row gutter={[16, 16]}>
        {stages.map((datum) => (
          <Col key={datum.code} xs={24} sm={12} xl={6}>
            <StageCard datum={compact ? { ...datum, facts: [] } : datum} />
          </Col>
        ))}
      </Row>

      {/* 图例 + 口径说明：颜色必须能被解释，否则橙色环会被当成告警噪音 */}
      <div
        style={{
          display: 'flex',
          flexWrap: 'wrap',
          alignItems: 'center',
          gap: 14,
          marginTop: 12,
          fontSize: 11,
          color: '#64748b',
        }}
      >
        {LEGEND.map((item) => (
          <span key={item.status} style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
            <span
              style={{
                width: 8,
                height: 8,
                borderRadius: 4,
                background: TONE[item.status].color,
                display: 'inline-block',
              }}
            />
            {item.text}
          </span>
        ))}
        <span style={{ flex: 1, minWidth: 240 }}>
          完成比 = 已实现节点数 / 计划节点数；「未接线」表示执行器齐全但没有任何生产代码驱动该流程。
        </span>
      </div>
    </div>
  );
}
