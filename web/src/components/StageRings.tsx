/**
 * 四阶段进度环 —— 如实展示 ①②③④ 四个阶段「做到了哪一步」。
 *
 * # 视觉语言：复用产品已有的手法，不另起一套
 *
 *   · 发光弧     —— `<filter>` + `feGaussianBlur stdDeviation="3.2"` + `feMerge`
 *                   （与 EvolutionRing.tsx:365-371 的 evo-glow 同参数）
 *   · 流动光效   —— `stroke-dashoffset` 关键帧 1.4s linear infinite（同 .evo-flow-line）
 *   · 呼吸脉冲   —— SVG `<animate attributeName="opacity">`（同 EvolutionRing 的脉冲光圈）
 *   · 中心大字   —— 先画模糊副本、再盖清晰字，得到霓虹描边感
 *   · 节点刻度   —— 沿极角分布的小圆点（同 EvolutionRing 的节点排布）
 *   · 气泡       —— 深色半透明 + 左侧彩色竖条 + 标题 + 明细（同 EvolutionRing 的当前节点气泡）
 *   · 面板       —— rgba(13,20,34,.72) + 1px #1a2540 + backdrop-blur（同 StarMap 的 PANEL_STYLE）
 *
 * # 诚实原则（本项目硬规则，优先于「好看」）
 *
 *   1. implemented 与 wired 是两个独立维度：implemented=true + wired=false 表示
 *      「能力齐全但流程没跑」，绝不画成满环绿色。
 *   2. 拿不到进度数据时环上留空并标「—」，不用 0% 冒充。
 *   3. 后端没有的接口就说没有，不造数据。
 *   4. 空环**不画流动光效**（流动 = 正在推进，那是假的），只用呼吸脉冲表示「空转待建」。
 *
 * 四阶段真实数据（2026-12 实测）：
 *   ① 接入  /access/plan            24 节点 + implemented + wired
 *   ② 进化  /evolution/plan         6 个控制节点定义（无 implemented/wired）+ /evolution/budget-plan 五级
 *   ③ 调度  无阶段进度接口
 *   ④ 执行  /experiment/pipeline-status 未注册（404）；N32 已废弃 23 节点执行路径
 */

import { useEffect, useId, useState } from 'react';
import { Col, Row, Tag, Typography } from 'antd';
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

/** 阶段状态：这些状态的运维含义完全不同，不能用一个布尔 done 表达。 */
export type StageStatus =
  | 'loading'
  /** 有进度数据且流程已接线。 */
  | 'ok'
  /** 有进度数据，但流程未被生产路径驱动（implemented 齐全、wired=false）。 */
  | 'unwired'
  /** 只有结构定义，接口不透出进度/接线字段 —— 无法计算完成度。 */
  | 'declared'
  /** 后端未提供该阶段的进度接口（能力缺失，不是故障）。 */
  | 'unsupported'
  /** 接口存在但本次加载失败（可重试）。 */
  | 'error';

/** 单个阶段环的展示模型。 */
export interface StageDatum {
  code: string;
  name: string;
  status: StageStatus;
  /** 完成比分子；null 表示「没有可用的进度数据」，不可用 0 代替。 */
  done: number | null;
  total: number | null;
  /** 有数据时圆心下方小字。 */
  ratioLabel: string;
  /** 环下方一行事实（必须来自接口）。 */
  headline: string;
  /** 为什么是这个状态。 */
  note: string;
  facts: string[];
  /** 气泡明细。 */
  details: string[];
  /** 环上刻度总数（沿极角均分）。 */
  tickTotal: number;
  /** 点亮的刻度数。 */
  tickLit: number;
  /** 点亮刻度的颜色。 */
  tickColor: string;
}

/** 状态 → 色调 / 标签。 */
const TONE: Record<StageStatus, { color: string; tagText: string; tagColor: string }> = {
  ok: { color: '#22c55e', tagText: '已接线', tagColor: 'green' },
  unwired: { color: '#f59e0b', tagText: '未接线', tagColor: 'orange' },
  declared: { color: '#22d3ee', tagText: '仅定义', tagColor: 'cyan' },
  unsupported: { color: '#64748b', tagText: '未提供', tagColor: 'default' },
  error: { color: '#ef4444', tagText: '加载失败', tagColor: 'red' },
  loading: { color: '#334155', tagText: '加载中', tagColor: 'default' },
};

/** 未点亮刻度（与底环同族，暗而不抢眼）。 */
const TICK_DIM = '#2c3e63';

// ---- 几何（viewBox 坐标系）----
const VIEW = 190;
const CX = VIEW / 2;
const RING_R = 70;
const RING_STROKE = 10;

/** 极坐标 → 直角坐标（12 点方向为 -90°，顺时针为正）。 */
function polar(deg: number, radius: number): { x: number; y: number } {
  const rad = (deg * Math.PI) / 180;
  return { x: CX + radius * Math.cos(rad), y: CX + radius * Math.sin(rad) };
}

/** 从 12 点顺时针扫过 ratio 圈的弧路径（满环由调用方改用 circle）。 */
function arcPath(ratio: number): string {
  const startDeg = -90;
  const endDeg = startDeg + 360 * Math.max(0.0001, Math.min(0.9999, ratio));
  const from = polar(startDeg, RING_R);
  const to = polar(endDeg, RING_R);
  const largeArc = ratio > 0.5 ? 1 : 0;
  return `M ${from.x.toFixed(2)} ${from.y.toFixed(2)} A ${RING_R} ${RING_R} 0 ${largeArc} 1 ${to.x.toFixed(2)} ${to.y.toFixed(2)}`;
}

/** 尊重系统「减少动态效果」偏好。 */
function usePrefersReducedMotion(): boolean {
  const [reduced, setReduced] = useState(false);

  useEffect(() => {
    if (typeof window === 'undefined' || !window.matchMedia) return;
    const mq = window.matchMedia('(prefers-reduced-motion: reduce)');
    setReduced(mq.matches);
    const onChange = (event: MediaQueryListEvent) => setReduced(event.matches);
    mq.addEventListener('change', onChange);
    return () => mq.removeEventListener('change', onChange);
  }, []);

  return reduced;
}

/** 环上刻度：沿极角均分，前 lit 个点亮。 */
function RingTicks({ total, lit, color }: { total: number; lit: number; color: string }) {
  if (total <= 0) return null;
  const dots = [];
  for (let i = 0; i < total; i += 1) {
    const p = polar(-90 + (360 / total) * i, RING_R);
    const on = i < lit;
    dots.push(
      <circle
        key={`tick-${i}`}
        cx={p.x}
        cy={p.y}
        r={on ? 2.7 : 2}
        fill={on ? color : TICK_DIM}
        opacity={on ? 0.95 : 0.8}
      />,
    );
  }
  return <g>{dots}</g>;
}

/** 发光进度环（纯 SVG，无第三方依赖）。 */
function GlowRing({
  datum,
  animate,
  reducedMotion,
  uid,
}: {
  datum: StageDatum;
  animate: boolean;
  reducedMotion: boolean;
  uid: string;
}) {
  const tone = TONE[datum.status];
  const hasRatio = datum.done !== null && datum.total !== null && datum.total > 0;
  const ratio = hasRatio
    ? Math.min(1, Math.max(0, (datum.done as number) / (datum.total as number)))
    : 0;
  const isFull = ratio >= 0.999;
  const motion = animate && !reducedMotion;

  // 四个环各自的 defs id 必须唯一，否则同页多实例会互相覆盖滤镜
  const glowId = `stage-glow-${uid}`;
  const flowId = `stage-flow-${uid}`;
  const haloId = `stage-halo-${uid}`;

  return (
    <svg
      width={VIEW}
      height={VIEW}
      viewBox={`0 0 ${VIEW} ${VIEW}`}
      style={{ display: 'block', overflow: 'visible' }}
      role="img"
      aria-label={`${datum.code} ${datum.name}：${
        hasRatio ? `${datum.done}/${datum.total}` : '无进度数据'
      }，${tone.tagText}`}
    >
      <defs>
        {/* 中心光晕：让环「悬」在面板上 */}
        <radialGradient id={haloId} cx="50%" cy="50%" r="50%">
          <stop offset="45%" stopColor="#0b1120" stopOpacity="0" />
          <stop offset="100%" stopColor={tone.color} stopOpacity="0.18" />
        </radialGradient>

        {/* 与 evo-flow 同形：本色 → 青 的流动渐变 */}
        <linearGradient id={flowId} x1="0" y1="0" x2="1" y2="1">
          <stop offset="0%" stopColor={tone.color} />
          <stop offset="100%" stopColor="#22d3ee" />
        </linearGradient>

        {/* 与 evo-glow 同参数：stdDeviation 3.2 + feMerge */}
        <filter id={glowId} x="-60%" y="-60%" width="220%" height="220%">
          <feGaussianBlur stdDeviation="3.2" result="blur" />
          <feMerge>
            <feMergeNode in="blur" />
            <feMergeNode in="SourceGraphic" />
          </feMerge>
        </filter>
      </defs>

      {/* 背景光晕 */}
      <circle cx={CX} cy={CX} r={RING_R + 24} fill={`url(#${haloId})`} />

      {/* 轨道底环 */}
      <circle cx={CX} cy={CX} r={RING_R} fill="none" stroke="#2c3e63" strokeWidth={RING_STROKE} opacity={0.55} />

      {/* 进度弧（有心数据才有）*/}
      {hasRatio &&
        (isFull ? (
          <circle
            cx={CX}
            cy={CX}
            r={RING_R}
            fill="none"
            stroke={tone.color}
            strokeWidth={RING_STROKE}
            strokeLinecap="round"
            filter={`url(#${glowId})`}
          />
        ) : (
          <path
            d={arcPath(ratio)}
            fill="none"
            stroke={tone.color}
            strokeWidth={RING_STROKE}
            strokeLinecap="round"
            filter={`url(#${glowId})`}
          />
        ))}

      {/* 流动光效：只给有心数据的环。空环流动 = 假装在推进，是造假 */}
      {motion &&
        hasRatio &&
        (isFull ? (
          <circle
            className="stage-flow-line"
            cx={CX}
            cy={CX}
            r={RING_R}
            fill="none"
            stroke={`url(#${flowId})`}
            strokeWidth={RING_STROKE - 3}
            strokeLinecap="round"
            strokeDasharray="14 22"
            opacity={0.95}
          />
        ) : (
          <path
            className="stage-flow-line"
            d={arcPath(ratio)}
            fill="none"
            stroke={`url(#${flowId})`}
            strokeWidth={RING_STROKE - 3}
            strokeLinecap="round"
            strokeDasharray="10 18"
            opacity={0.95}
          />
        ))}

      {/* 空环：虚光 + 呼吸脉冲。发光但不流动，因为没有任何推进 */}
      {!hasRatio && (
        <circle
          cx={CX}
          cy={CX}
          r={RING_R}
          fill="none"
          stroke={tone.color}
          strokeWidth={2.4}
          strokeDasharray="2 9"
          strokeLinecap="round"
          filter={`url(#${glowId})`}
          opacity={0.42}
        >
          {motion && (
            <animate
              attributeName="opacity"
              values="0.25;0.55;0.25"
              dur="3s"
              repeatCount="indefinite"
            />
          )}
        </circle>
      )}

      {/* 节点刻度 */}
      <RingTicks total={datum.tickTotal} lit={datum.tickLit} color={datum.tickColor} />

      {/* 中心大字：模糊副本 ⇒ 霓虹描边 */}
      <text
        x={CX}
        y={CX - 4}
        textAnchor="middle"
        dominantBaseline="middle"
        fontSize={hasRatio ? 33 : 40}
        fontWeight={700}
        letterSpacing={0.5}
        fill={hasRatio ? tone.color : '#93a3bd'}
        filter={`url(#${glowId})`}
        opacity={0.9}
      >
        {hasRatio ? `${datum.done}/${datum.total}` : '—'}
      </text>
      <text
        x={CX}
        y={CX - 4}
        textAnchor="middle"
        dominantBaseline="middle"
        fontSize={hasRatio ? 33 : 40}
        fontWeight={700}
        letterSpacing={0.5}
        fill="#e6edf7"
      >
        {hasRatio ? `${datum.done}/${datum.total}` : '—'}
      </text>

      {/* 圆心下方小字 */}
      <text x={CX} y={CX + 22} textAnchor="middle" fontSize={10} letterSpacing={1.4} fill="#93a3bd">
        {hasRatio ? datum.ratioLabel : '无进度数据'}
      </text>
    </svg>
  );
}

/** 明细气泡：深色半透明 + 左侧彩色竖条（同 EvolutionRing 的当前节点气泡）。 */
function DetailBubble({ datum, visible }: { datum: StageDatum; visible: boolean }) {
  const tone = TONE[datum.status];
  if (!visible) return null;

  return (
    <div
      style={{
        position: 'absolute',
        left: '50%',
        top: '100%',
        transform: 'translate(-50%, 8px)',
        width: 272,
        maxHeight: 260,
        overflow: 'auto',
        zIndex: 40,
        padding: '9px 11px 10px',
        background: 'rgba(13, 20, 34, 0.96)',
        border: '1px solid #22304d',
        borderLeft: `3px solid ${tone.color}`,
        borderRadius: 8,
        boxShadow: '0 14px 34px rgba(2, 8, 20, 0.72)',
        backdropFilter: 'blur(8px)',
        textAlign: 'left',
        pointerEvents: 'none',
      }}
    >
      <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 6 }}>
        <span style={{ color: tone.color, fontSize: 11.5, fontWeight: 600, letterSpacing: 0.4 }}>
          {datum.code} {datum.name}
        </span>
        <span style={{ color: '#64748b', fontSize: 10.5 }}>{tone.tagText}</span>
      </div>
      <div style={{ marginTop: 6, display: 'flex', flexDirection: 'column', gap: 3 }}>
        {datum.details.length === 0 ? (
          <div style={{ color: '#93a3bd', fontSize: 11.5 }}>无更多明细</div>
        ) : (
          datum.details.map((line, index) => (
            <div
              key={`${datum.code}-d-${index}`}
              style={{ display: 'flex', gap: 5, fontSize: 11.5, lineHeight: 1.5, color: '#cbd5e1' }}
            >
              <span style={{ color: tone.color, flex: '0 0 auto' }}>•</span>
              <span style={{ wordBreak: 'break-word' }}>{line}</span>
            </div>
          ))
        )}
      </div>
    </div>
  );
}

/** 单个阶段面板。 */
function StagePanel({
  datum,
  animate,
  reducedMotion,
  pinned,
  onPin,
}: {
  datum: StageDatum;
  animate: boolean;
  reducedMotion: boolean;
  pinned: string | null;
  onPin: (key: string | null) => void;
}) {
  const tone = TONE[datum.status];
  const uid = useId().replace(/:/g, '');
  const [hovered, setHovered] = useState(false);
  const visible = hovered || pinned === datum.code;

  return (
    <div
      style={{ position: 'relative', height: '100%' }}
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
      onClick={() => onPin(pinned === datum.code ? null : datum.code)}
      role="button"
      tabIndex={0}
      onKeyDown={(event) => {
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault();
          onPin(pinned === datum.code ? null : datum.code);
        }
      }}
      aria-label={`${datum.code} ${datum.name} 明细`}
    >
      <div
        style={{
          padding: '10px 12px 10px',
          background: 'rgba(13, 20, 34, 0.72)',
          border: `1px solid ${visible ? tone.color : '#1a2540'}`,
          borderRadius: 12,
          backdropFilter: 'blur(6px)',
          boxShadow: visible ? `0 0 0 1px ${tone.color}33, 0 10px 28px rgba(2,8,20,.55)` : 'none',
          transition: 'border-color .2s, box-shadow .2s',
          cursor: 'pointer',
          height: '100%',
          display: 'flex',
          flexDirection: 'column',
          alignItems: 'center',
          gap: 4,
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, justifyContent: 'center' }}>
          <Text style={{ color: tone.color, fontSize: 14, fontWeight: 700 }}>{datum.code}</Text>
          <Text strong style={{ fontSize: 13, color: '#e6edf7' }}>
            {datum.name}
          </Text>
          <Tag color={tone.tagColor} style={{ marginInlineEnd: 0, fontSize: 10.5, lineHeight: '16px' }}>
            {tone.tagText}
          </Tag>
        </div>

        <GlowRing datum={datum} animate={animate} reducedMotion={reducedMotion} uid={uid} />

        <div style={{ textAlign: 'center', lineHeight: 1.45, width: '100%' }}>
          <div style={{ fontSize: 11.5, color: tone.color }}>{datum.headline}</div>
          <div
            style={{
              marginTop: 2,
              fontSize: 10.5,
              color: '#93a3bd',
              display: '-webkit-box',
              WebkitLineClamp: 2,
              WebkitBoxOrient: 'vertical',
              overflow: 'hidden',
              wordBreak: 'break-word',
              minHeight: 30,
            }}
          >
            {datum.note}
          </div>
          {datum.facts.map((fact) => (
            <div key={fact} className="mono" style={{ fontSize: 9.5, color: '#64748b' }}>
              {fact}
            </div>
          ))}
        </div>
      </div>

      <DetailBubble datum={datum} visible={visible} />
    </div>
  );
}

/** ① 接入：24 节点计划 + 流程级接线状态。 */
function buildAccessStage(q: UseQueryResult<AccessPlanResponse>): StageDatum {
  const base: Omit<StageDatum, 'status' | 'done' | 'total' | 'headline' | 'note' | 'facts' | 'details'> = {
    code: '①',
    name: '接入',
    ratioLabel: '节点已实现',
    tickTotal: 0,
    tickLit: 0,
    tickColor: '#22c55e',
  };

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
      details: ['GET /api/v1/access/plan 失败', (q.error as Error)?.message || '未知错误'],
    };
  }

  const plan = q.data;
  const implemented = plan.nodes.filter((node) => node.implemented).length;
  const optionalCount = plan.nodes.filter((node) => node.optional).length;
  const unwired = !plan.wired;

  // 未接线时把「全部实现」说出来，但用橙色 + 明确措辞，避免被读成「流程可用」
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
    tickTotal: plan.total,
    tickLit: implemented,
    facts: [`分组 ${plan.groups.length} 类`, `可选节点 ${optionalCount} 个`],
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
 * 所以**不能**算完成度 —— 用 declared 状态如实说「只定义了结构」。
 */
function buildEvolutionStage(
  plan: UseQueryResult<EvolutionPlanResponse>,
  budget: UseQueryResult<EvolutionBudgetPlan>,
): StageDatum {
  const base: Omit<StageDatum, 'status' | 'done' | 'total' | 'headline' | 'note' | 'facts' | 'details'> = {
    code: '②',
    name: '进化',
    ratioLabel: '仅定义',
    tickTotal: 0,
    tickLit: 0,
    tickColor: '#22d3ee',
  };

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

  // 预算层级作为子项展示：静态层级定义，不是运行进度
  if (budget.data) {
    facts.push(`预算层级 ${budget.data.depth} 级`);
    details.push(`预算层级 ${budget.data.depth} 级（静态定义，非运行进度）：`);
    for (const level of budget.data.levels) {
      details.push(`  L${level.level} ${level.owner} — ${level.scope}`);
    }
  } else if (budget.isError) {
    facts.push('预算层级读取失败');
    details.push(
      `GET /api/v1/evolution/budget-plan 失败：${(budget.error as Error)?.message || '未知错误'}`,
    );
  }

  details.push('说明：该接口只透出节点定义，不含 implemented / wired，故不计算完成度。');

  return {
    ...base,
    status: 'declared',
    done: null,
    total: data.total,
    headline: `已定义 ${data.total} 个控制节点`,
    note: '接口只给节点定义，未透出实现/接线状态 —— 无法计算完成度',
    // 6 个控制节点确实都有定义，故刻度点亮；但它们不是「已实现」，中心不给百分比
    tickTotal: data.total,
    tickLit: data.total,
    facts,
    details,
  };
}

/**
 * ③ 调度：后端没有阶段进度接口。
 *
 * 它确实有 13 个 plan 端点（hypothesis/* 5 个、candidate/* 8 个），
 * 但返回的是规则/协议描述（operations / states / rules），没有进度计数。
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
    // 12 个空刻度：只是「空表盘」，一个都不点亮 —— 这一层没有可量化的节点
    tickTotal: 12,
    tickLit: 0,
    tickColor: '#22d3ee',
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
 * 用 probe 而非直接请求：需要把「后端没这个路由（404）」与「路由在但这次失败」
 * 分开显示 —— 前者是能力缺失，后者是故障。
 */
function buildExecutionStage(q: UseQueryResult<ProbeResult<unknown>>): StageDatum {
  const base: Omit<StageDatum, 'status' | 'done' | 'total' | 'headline' | 'note' | 'facts' | 'details'> = {
    code: '④',
    name: '执行',
    ratioLabel: '',
    tickTotal: 12,
    tickLit: 0,
    tickColor: '#3b82f6',
  };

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
    const message =
      result && result.status === 'error' ? result.message : (q.error as Error)?.message || '未知错误';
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
        'GET /api/v1/experiment/pipeline-status → 404，路由表没有该路径（cmd/rsi-web/main.go 未注册）。',
        '原因不是漏做：docs/decisions/n32-dual-execution-layer-decision.md 的结论是',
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
    details: [
      'GET /api/v1/experiment/pipeline-status 返回 200',
      '前端尚未适配该接口的字段结构。',
    ],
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

/** 图例：说明颜色各自代表什么。 */
const LEGEND: Array<{ status: StageStatus; text: string }> = [
  { status: 'ok', text: '流程已接线' },
  { status: 'unwired', text: '已实现但未接线' },
  { status: 'declared', text: '仅结构定义' },
  { status: 'unsupported', text: '无进度接口' },
  { status: 'error', text: '加载失败' },
];

/** 四阶段进度环的属性。 */
export interface StageRingsProps {
  /** 是否开启动效（流动光效 / 呼吸脉冲）。关闭后只保留静态发光。 */
  animate?: boolean;
}

/**
 * 四阶段进度环：① 接入 / ② 进化 / ③ 调度 / ④ 执行。
 *
 * 自带数据加载，可在任意页面复用（总览页与任务页共用同一份 query 缓存）。
 * 一行四个紧凑发光环，刻意不和星图抢视觉焦点。
 */
export default function StageRings({ animate = true }: StageRingsProps) {
  const stages = useStageData();
  const reducedMotion = usePrefersReducedMotion();
  const [pinned, setPinned] = useState<string | null>(null);

  return (
    <div>
      {/* 流动光效关键帧：与 EvolutionRing 的 evo-flow-move 同节奏（1.4s linear） */}
      <style>{`
        @keyframes stage-flow-move {
          from { stroke-dashoffset: 52; }
          to { stroke-dashoffset: 0; }
        }
        .stage-flow-line { animation: stage-flow-move 1.4s linear infinite; }
        @media (prefers-reduced-motion: reduce) {
          .stage-flow-line { animation: none; }
        }
      `}</style>

      <Row gutter={[14, 14]}>
        {stages.map((datum) => (
          <Col key={datum.code} xs={24} sm={12} xl={6}>
            <StagePanel
              datum={datum}
              animate={animate}
              reducedMotion={reducedMotion}
              pinned={pinned}
              onPin={setPinned}
            />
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
                boxShadow: `0 0 6px ${TONE[item.status].color}`,
                display: 'inline-block',
              }}
            />
            {item.text}
          </span>
        ))}
        <span style={{ flex: 1, minWidth: 240 }}>
          完成比 = 已实现节点数 / 计划节点数；「未接线」表示执行器齐全但没有任何生产代码驱动该流程。
          悬停或点击任一环查看明细。
        </span>
      </div>
    </div>
  );
}
