/**
 * RSI 进化圆环 —— 任务流水线的环形可视化（纯 SVG，无第三方依赖）。
 *
 * 视觉结构：
 *   · 外环按顺时针排布 10 个流水线节点（FLOW_STATES），节点连线为圆弧轨道；
 *   · 节点三态：已完成（绿色实心 + 微光）/ 当前执行（高亮 + 脉冲光圈）/ 未开始（暗灰小点）；
 *   · 圆心大字显示「第 N 轮」（round = 0 时显示「准备中」）；
 *   · 当前节点通过一条引导线挂出气泡，说明该节点正在做的事；候选 / 实验 / 评价节点
 *     会逐条列出具体条目（如每个实验的配置摘要），而不只是一句话。
 *
 * 气泡固定在画布右侧的空白区（不遮挡圆环，也不会溢出容器），通过引导线与当前节点相连，
 * 因此节点位置在任意角度都能保持可读。
 *
 * 动画开关（animate）关闭时：不渲染脉冲光圈、不渲染流动光效，圆环静态展示最终状态。
 */

import { useMemo } from 'react';
import { Button, Slider, Space, Typography } from 'antd';
import {
  PauseCircleOutlined,
  PlayCircleOutlined,
  StepBackwardOutlined,
  StepForwardOutlined,
} from '@ant-design/icons';
import type { ReplaySpeed, RingEvent, TaskEventTimeline } from '../hooks/useTaskEvents';

const { Text } = Typography;

/** 任务状态机的 10 个流水线节点（顺序即圆环顺时针顺序）。 */
export const FLOW_STATES: string[] = [
  'CREATED',
  'DISCOVERING',
  'BASELINING',
  'ANALYZING',
  'PLANNING',
  'OPTIMIZING',
  'EXPERIMENTING',
  'EVALUATING',
  'ITERATING',
  'COMPLETED',
];

/** 节点中文名（气泡标题用）。 */
const STAGE_LABEL: Record<string, string> = {
  CREATED: '任务创建',
  DISCOVERING: '程序发现',
  BASELINING: '基线采集',
  ANALYZING: '瓶颈分析',
  PLANNING: '实验规划',
  OPTIMIZING: '候选生成',
  EXPERIMENTING: '实验执行',
  EVALUATING: '候选评价',
  ITERATING: '轮次迭代',
  COMPLETED: '优化完成',
};

/** 节点职责兜底文案：该节点尚无事件时，气泡用它说明「正在做什么」。 */
const STAGE_DESC: Record<string, string> = {
  CREATED: '任务已创建，等待调度器分配适配器与执行资源。',
  DISCOVERING: '静态分析程序，发现可调参数、能力边界与调用图。',
  BASELINING: '按基线配置采集指标，作为后续改善率的参照系。',
  ANALYZING: '分析基线指标，定位性能瓶颈并形成优化假设。',
  PLANNING: '规划本轮实验计划、预算分配与搜索策略。',
  OPTIMIZING: '按计划生成候选配置（或源码 patch）。',
  EXPERIMENTING: '在隔离环境逐个执行候选实验并采集指标。',
  EVALUATING: '校验候选正确性、评价指标并更新 Pareto 前沿。',
  ITERATING: '汇总本轮结果，回流为下一轮的先验。',
  COMPLETED: '闭环结束，产出最终方案与可下载产物。',
};

/** 需要展开「具体条目」而非一句话的节点：候选 / 实验 / 评价。 */
const LIST_STAGES = new Set(['OPTIMIZING', 'EXPERIMENTING', 'EVALUATING']);

/** 气泡里最多展示的条目数。 */
const MAX_BUBBLE_ITEMS = 4;

// ---- 画布几何（viewBox 坐标系，实际渲染按容器宽度等比缩放）----
/** 画布宽（右侧留给气泡）。 */
const VIEW_W = 660;
/** 画布高。 */
const VIEW_H = 470;
/** 圆环圆心。 */
const CX = 226;
const CY = 235;
/** 节点所在半径。 */
const RING_R = 145;
/** 节点文字标签所在半径（在轨道内侧，避免超出画布）。 */
const LABEL_R = 112;
/** 气泡左边缘 x（画布右侧空白区）。 */
const BUBBLE_X = 408;
/** 气泡宽度。 */
const BUBBLE_W = 244;
/** 气泡估算高度的一半（用于纵向夹紧，避免贴边）。 */
const BUBBLE_HALF = 62;

const NODE_COUNT = FLOW_STATES.length;
const SEGMENT_DEG = 360 / NODE_COUNT;

const COLORS = {
  done: '#22c55e',
  current: '#3b82f6',
  pending: '#1b2740',
  pendingStroke: '#2c3e63',
  error: '#ef4444',
  text: '#e6edf7',
  dim: '#93a3bd',
  faint: '#64748b',
  panel: '#182238',
  border: '#22304d',
} as const;

/** 节点状态：已完成 / 当前执行 / 未开始 / 异常终止。 */
type RingNodeState = 'done' | 'current' | 'pending' | 'error';

/** 圆环上单个节点的完整派生信息。 */
interface RingNode {
  stage: string;
  index: number;
  state: RingNodeState;
  /** 节点圆心（viewBox 坐标）。 */
  x: number;
  y: number;
  /** 节点标签锚点（viewBox 坐标）。 */
  labelX: number;
  labelY: number;
  labelAnchor: 'start' | 'middle' | 'end';
  /** 落在该阶段上的（已回放的）事件。 */
  events: RingEvent[];
  /** 中文阶段名。 */
  heading: string;
}

/** 圆环整体派生模型。 */
interface RingModel {
  nodes: RingNode[];
  currentIndex: number;
  /** 当前最大轮次；0 表示尚未进入轮次阶段。 */
  round: number;
  /** 已推进（到达过）的节点数，含当前节点。 */
  doneCount: number;
}

/**
 * 极坐标 → 直角坐标（角度从 12 点方向开始，顺时针为正）。
 *
 * @param radius 半径。
 * @param index 节点序号（0..N-1）。
 */
function polar(radius: number, index: number): { x: number; y: number } {
  const deg = -90 + SEGMENT_DEG * index;
  const rad = (deg * Math.PI) / 180;
  return { x: CX + radius * Math.cos(rad), y: CY + radius * Math.sin(rad) };
}

/** 取节点 i 的角度余弦（用于决定标签锚点朝向）。 */
function cosOf(index: number): number {
  return Math.cos(((-90 + SEGMENT_DEG * index) * Math.PI) / 180);
}

/**
 * 生成节点 i → 节点 i+1 的圆弧路径（顺时针）。
 *
 * @param index 起始节点序号。
 * @param radius 圆弧半径。
 */
function arcSegment(index: number, radius: number): string {
  const from = polar(radius, index);
  const to = polar(radius, (index + 1) % NODE_COUNT);
  const largeArc = SEGMENT_DEG > 180 ? 1 : 0;
  return `M ${from.x.toFixed(2)} ${from.y.toFixed(2)} A ${radius} ${radius} 0 ${largeArc} 1 ${to.x.toFixed(2)} ${to.y.toFixed(2)}`;
}

/** 读取事件所属阶段；非流水线阶段返回空串。 */
function stageOf(event: RingEvent): string {
  const stage = event.stage ?? '';
  return FLOW_STATES.includes(stage) ? stage : '';
}

/**
 * 由「已回放事件 + 任务状态」派生圆环模型。
 *
 * 当前节点取「最后一条带 stage 的事件」所属阶段；到达过的阶段由 visited 集合记录，
 * 因此多轮迭代（ITERATING → OPTIMIZING）不会让已完成的节点视觉回退。
 *
 * @param events 已回放到当前时刻的事件（按 seq 升序）。
 * @param status 任务状态；空串表示正在回放中（不参与收尾判定）。
 */
function buildRing(events: RingEvent[], status: string): RingModel {
  const visited = new Set<number>();
  let maxReached = -1;
  let lastIndex = -1;

  for (const event of events) {
    const stage = stageOf(event);
    if (!stage) continue;
    const index = FLOW_STATES.indexOf(stage);
    if (index < 0) continue;
    visited.add(index);
    lastIndex = index;
    // 记录「到达过的最靠后阶段」：事件可能乱序（SSE 补发历史 / 多轮迭代 stage 回退），
    // 只看最后一条会把已完成节点误判成当前节点。
    if (index > maxReached) maxReached = index;
  }

  // 当前节点优先取进度最靠后的阶段，而不是「最后一条事件」。
  // 只有在完全没有历史时才退化到按任务状态定位。
  let currentIndex = maxReached;
  if (currentIndex < 0) {
    // 没有任何带 stage 的事件（旧任务 / 刚创建）：退化为按任务状态定位。
    const index = FLOW_STATES.indexOf(status);
    currentIndex = index >= 0 ? index : 0;
    for (let i = 0; i <= currentIndex; i += 1) visited.add(i);
  } else {
    // 保证 currentIndex 之前的所有节点都算「已完成」（视觉连续，不留空洞）
    for (let i = 0; i < currentIndex; i += 1) visited.add(i);
  }

  // 多轮迭代场景：如果曾经到达 ITERATING 之后又回到 OPTIMIZING/EXPERIMENTING，
  // maxReached 会停在靠后阶段；此时以最后一条事件为准更能反映「当前正在做什么」。
  // 仅当最后一条属于「回溯轮次」（OPTIMIZING..EVALUATING 区间）且 maxReached 已超过它时才采用。
  if (lastIndex >= 0 && lastIndex < maxReached) {
    const ITER_START = FLOW_STATES.indexOf('OPTIMIZING');
    const ITER_END = FLOW_STATES.indexOf('ITERATING');
    const isIterativeBacktrack =
      maxReached >= ITER_END && lastIndex >= ITER_START && lastIndex < ITER_END;
    if (isIterativeBacktrack) currentIndex = lastIndex;
  }

  if (status === 'COMPLETED') {
    for (let i = 0; i < NODE_COUNT; i += 1) visited.add(i);
    currentIndex = NODE_COUNT - 1;
  }

  const isAbnormal = status === 'FAILED' || status === 'CANCELLED';
  const round = events.reduce((max, event) => Math.max(max, event.round ?? 0), 0);

  const nodes: RingNode[] = FLOW_STATES.map((stage, index) => {
    let state: RingNodeState;
    if (index === currentIndex) {
      state = isAbnormal ? 'error' : 'current';
    } else if (visited.has(index)) {
      state = 'done';
    } else {
      state = 'pending';
    }

    const position = polar(RING_R, index);
    const label = polar(LABEL_R, index);
    const cos = cosOf(index);
    const labelAnchor: 'start' | 'middle' | 'end' = cos > 0.25 ? 'start' : cos < -0.25 ? 'end' : 'middle';

    return {
      stage,
      index,
      state,
      x: position.x,
      y: position.y,
      labelX: label.x,
      labelY: label.y,
      labelAnchor,
      events: events.filter((event) => stageOf(event) === stage),
      heading: STAGE_LABEL[stage] ?? stage,
    };
  });

  // 计数含当前节点：语义是「已经推进到第几个节点」。
  const doneCount = nodes.filter((node) => node.state !== 'pending').length;
  return { nodes, currentIndex, round, doneCount };
}

/** 节点对应主色。 */
function nodeColor(state: RingNodeState): string {
  if (state === 'done') return COLORS.done;
  if (state === 'current') return COLORS.current;
  if (state === 'error') return COLORS.error;
  return COLORS.pendingStroke;
}

/** 节点标签颜色（未开始的节点压暗）。 */
function labelColor(state: RingNodeState): string {
  if (state === 'done') return '#7ee2a5';
  if (state === 'current') return COLORS.text;
  if (state === 'error') return '#fca5a5';
  return '#54658a';
}

/** 数值夹紧。 */
function clamp(value: number, min: number, max: number): number {
  return Math.min(Math.max(value, min), max);
}

/** EvolutionRing 组件属性。 */
export interface EvolutionRingProps {
  /** 已回放到当前时刻的事件（按 seq 升序）。 */
  events: RingEvent[];
  /** 任务状态；空串表示回放中（不做收尾着色）。 */
  status: string;
  /** 是否开启实时动画（脉冲光圈 / 流动光效）。 */
  animate?: boolean;
  /** 是否已回放到时间线末尾。 */
  atEnd?: boolean;
  /** SSE 是否在线（用于中心区标注「实时 / 回放」）。 */
  live?: boolean;
}

/**
 * 进化圆环：环形流水线 + 中心轮次 + 当前节点气泡。
 */
export default function EvolutionRing({
  events,
  status,
  animate = true,
  atEnd = true,
  live = false,
}: EvolutionRingProps) {
  const model = useMemo(() => buildRing(events, status), [events, status]);
  const current = model.nodes[model.currentIndex] ?? model.nodes[0];
  const currentColor = nodeColor(current.state);

  const segments = useMemo(() => FLOW_STATES.map((_, index) => arcSegment(index, RING_R)), []);

  /** 指向当前节点的最后一段圆弧（有流动光效）。 */
  const leadingSegment = (model.currentIndex - 1 + NODE_COUNT) % NODE_COUNT;
  const isSegmentDone = (index: number): boolean => {
    const from = model.nodes[index];
    const to = model.nodes[(index + 1) % NODE_COUNT];
    return from.state !== 'pending' && to.state !== 'pending';
  };

  const listMode = LIST_STAGES.has(current.stage) && current.events.length > 0;
  const bubbleLines: string[] = listMode
    ? current.events.slice(-MAX_BUBBLE_ITEMS).map((event) => event.message)
    : [
        current.events.length > 0
          ? current.events[current.events.length - 1].message
          : STAGE_DESC[current.stage] ?? '等待进入该阶段',
      ];

  /** 气泡纵向中心：跟随节点，但夹紧在画布内。 */
  const bubbleCY = clamp(current.y, BUBBLE_HALF + 8, VIEW_H - BUBBLE_HALF - 8);
  /** 引导线：从当前节点平滑连到气泡左边缘。 */
  const leaderPath = `M ${current.x.toFixed(1)} ${current.y.toFixed(1)} Q ${(BUBBLE_X - 56).toFixed(1)} ${current.y.toFixed(1)} ${(BUBBLE_X - 10).toFixed(1)} ${bubbleCY.toFixed(1)}`;

  const roundTitle = model.round > 0 ? `第 ${model.round} 轮` : '准备中';
  const roundSubtitle = model.round > 0 ? `ROUND ${model.round}` : 'PENDING START';

  return (
    <div style={{ position: 'relative', width: '100%', maxWidth: VIEW_W, margin: '0 auto' }}>
      <svg
        viewBox={`0 0 ${VIEW_W} ${VIEW_H}`}
        width="100%"
        style={{ display: 'block', height: 'auto' }}
        role="img"
        aria-label={`优化流水线圆环，当前 ${roundTitle}，当前节点 ${current.stage}`}
      >
        <defs>
          <radialGradient id="evo-halo" cx="50%" cy="50%" r="50%">
            <stop offset="52%" stopColor="#0f1729" stopOpacity="0" />
            <stop offset="100%" stopColor="#1b3a63" stopOpacity="0.5" />
          </radialGradient>
          <linearGradient id="evo-flow" x1="0" y1="0" x2="1" y2="1">
            <stop offset="0%" stopColor="#22c55e" />
            <stop offset="100%" stopColor="#22d3ee" />
          </linearGradient>
          <filter id="evo-glow" x="-80%" y="-80%" width="260%" height="260%">
            <feGaussianBlur stdDeviation="3.2" result="blur" />
            <feMerge>
              <feMergeNode in="blur" />
              <feMergeNode in="SourceGraphic" />
            </feMerge>
          </filter>
          <style>{`
            @keyframes evo-flow-move {
              from { stroke-dashoffset: 52; }
              to { stroke-dashoffset: 0; }
            }
            .evo-flow-line {
              animation: evo-flow-move 1.4s linear infinite;
            }
          `}</style>
        </defs>

        {/* 背景光晕 */}
        <circle cx={CX} cy={CY} r={RING_R + 44} fill="url(#evo-halo)" />

        {/* 环形轨道 */}
        <circle cx={CX} cy={CY} r={RING_R} fill="none" stroke="#16203a" strokeWidth={7} strokeLinecap="round" />

        {/* 节点连线：已完成段有流动光效 */}
        {segments.map((path, index) => {
          const done = isSegmentDone(index);
          const flowing = done && animate && index === leadingSegment && model.currentIndex > 0;
          return (
            <g key={`seg-${FLOW_STATES[index]}`}>
              <path
                d={path}
                fill="none"
                stroke={done ? COLORS.done : COLORS.pendingStroke}
                strokeOpacity={done ? 0.5 : 0.9}
                strokeWidth={done ? 3 : 2}
                strokeLinecap="round"
              />
              {flowing && (
                <path
                  className="evo-flow-line"
                  d={path}
                  fill="none"
                  stroke="url(#evo-flow)"
                  strokeWidth={3}
                  strokeLinecap="round"
                  strokeDasharray="10 16"
                  opacity={0.95}
                />
              )}
            </g>
          );
        })}

        {/* 当前节点 → 气泡的引导线 */}
        <path d={leaderPath} fill="none" stroke={currentColor} strokeOpacity={0.45} strokeWidth={1.2} strokeDasharray="4 4" />

        {/* 节点 */}
        {model.nodes.map((node) => {
          const color = nodeColor(node.state);
          const solid = node.state !== 'pending';
          const radius =
            node.state === 'pending' ? 5.5 : node.state === 'current' || node.state === 'error' ? 10 : 8.5;
          return (
            <g key={node.stage}>
              {node.state === 'current' && (
                <>
                  <circle cx={node.x} cy={node.y} r={16} fill={color} opacity={0.16} />
                  {animate ? (
                    <circle cx={node.x} cy={node.y} r={radius + 2} fill="none" stroke={color} strokeWidth={2}>
                      <animate
                        attributeName="r"
                        values={`${radius + 2};${radius + 22}`}
                        dur="1.9s"
                        repeatCount="indefinite"
                      />
                      <animate attributeName="opacity" values="0.65;0" dur="1.9s" repeatCount="indefinite" />
                    </circle>
                  ) : (
                    <circle
                      cx={node.x}
                      cy={node.y}
                      r={radius + 6}
                      fill="none"
                      stroke={color}
                      strokeOpacity={0.4}
                      strokeWidth={1.5}
                    />
                  )}
                </>
              )}
              <circle
                cx={node.x}
                cy={node.y}
                r={radius}
                fill={solid ? color : COLORS.pending}
                stroke={solid ? color : COLORS.pendingStroke}
                strokeWidth={solid ? 0 : 1.5}
                filter={solid ? 'url(#evo-glow)' : undefined}
              />
              <text
                x={node.labelX}
                y={node.labelY}
                textAnchor={node.labelAnchor}
                dominantBaseline="middle"
                fontSize={9}
                letterSpacing={0.7}
                fill={labelColor(node.state)}
              >
                {node.stage}
              </text>
            </g>
          );
        })}

        {/* 圆心：轮次 + 进度 */}
        <text x={CX} y={CY - 2} textAnchor="middle" fontSize={36} fontWeight={700} letterSpacing={1} fill={COLORS.text}>
          {roundTitle}
        </text>
        <text x={CX} y={CY + 24} textAnchor="middle" fontSize={10} letterSpacing={2.2} fill={COLORS.faint}>
          {roundSubtitle}
        </text>
        <text x={CX} y={CY + 46} textAnchor="middle" fontSize={10.5} fill={COLORS.dim}>
          {`已推进 ${model.doneCount} / ${NODE_COUNT} 节点`}
        </text>
        <text
          x={CX}
          y={CY + 66}
          textAnchor="middle"
          fontSize={10}
          fill={live && atEnd ? '#22d3ee' : COLORS.faint}
        >
          {live && atEnd ? '● 实时事件流' : atEnd ? '历史回放 · 已到末尾' : '历史回放 · 回放中'}
        </text>

        {/* 气泡指向节点的小圆点 */}
        <circle cx={current.x} cy={current.y} r={2.4} fill={currentColor} />
      </svg>

      {/* 当前节点气泡（固定在画布右侧空白区，用百分比定位以跟随缩放） */}
      <div
        style={{
          position: 'absolute',
          left: `${((BUBBLE_X / VIEW_W) * 100).toFixed(2)}%`,
          top: `${((bubbleCY / VIEW_H) * 100).toFixed(2)}%`,
          transform: 'translateY(-50%)',
          width: `${((BUBBLE_W / VIEW_W) * 100).toFixed(2)}%`,
          padding: '9px 11px 10px',
          background: COLORS.panel,
          border: `1px solid ${COLORS.border}`,
          borderLeft: `3px solid ${currentColor}`,
          borderRadius: 8,
          boxShadow: '0 10px 26px rgba(2, 8, 20, 0.55)',
          pointerEvents: 'none',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
          <Text style={{ color: currentColor, fontSize: 11.5, fontWeight: 600, letterSpacing: 0.4 }}>
            {current.stage}
          </Text>
          <Text type="secondary" style={{ fontSize: 10.5 }}>
            {current.heading}
          </Text>
        </div>
        <div style={{ marginTop: 5, display: 'flex', flexDirection: 'column', gap: 3 }}>
          {bubbleLines.map((line, index) => (
            <div
              key={`${current.stage}-${index}`}
              style={{
                display: 'flex',
                gap: 5,
                fontSize: 11.5,
                lineHeight: 1.45,
                color: listMode ? '#cbd5e1' : COLORS.dim,
              }}
            >
              {listMode && <span style={{ color: currentColor, flex: '0 0 auto' }}>•</span>}
              <span
                style={{
                  overflow: 'hidden',
                  display: '-webkit-box',
                  WebkitLineClamp: listMode ? 1 : 3,
                  WebkitBoxOrient: 'vertical',
                  wordBreak: 'break-word',
                }}
              >
                {line}
              </span>
            </div>
          ))}
          {listMode && current.events.length > MAX_BUBBLE_ITEMS && (
            <Text type="secondary" style={{ fontSize: 10.5 }}>
              {`… 共 ${current.events.length} 条，详见下方事件流`}
            </Text>
          )}
        </div>
      </div>
    </div>
  );
}

/** 回放控制条属性。 */
export interface ReplayBarProps {
  /** useTaskEvents 返回的时间线对象。 */
  timeline: TaskEventTimeline;
}

/** 可选播放速度。 */
const SPEEDS: ReplaySpeed[] = [1, 2, 4];

/**
 * 回放控制条：上一步 / 播放 / 暂停 / 下一步 / 速度 / 进度条。
 *
 * 拖动进度条 = 直接把回放游标移到任意时刻，圆环与气泡会按事件序列重建该时刻的画面。
 */
export function ReplayBar({ timeline }: ReplayBarProps) {
  const { cursor, total, playing, speed, atEnd } = timeline;
  const sliderMax = Math.max(1, total);

  return (
    <div
      style={{
        display: 'flex',
        alignItems: 'center',
        gap: 12,
        flexWrap: 'wrap',
        marginTop: 12,
        padding: '10px 12px',
        background: '#0f172a',
        border: `1px solid ${COLORS.border}`,
        borderRadius: 8,
      }}
    >
      <Space size={6}>
        <Button
          size="small"
          icon={<StepBackwardOutlined />}
          disabled={cursor <= 0}
          onClick={timeline.stepBack}
        >
          上一步
        </Button>
        <Button
          size="small"
          type={playing ? 'default' : 'primary'}
          icon={playing ? <PauseCircleOutlined /> : <PlayCircleOutlined />}
          disabled={total === 0}
          onClick={timeline.togglePlay}
        >
          {playing ? '暂停' : '播放'}
        </Button>
        <Button size="small" icon={<StepForwardOutlined />} disabled={atEnd} onClick={timeline.stepForward}>
          下一步
        </Button>
      </Space>

      <Space size={4}>
        <Text type="secondary" style={{ fontSize: 11.5 }}>
          速度
        </Text>
        <Space.Compact size="small">
          {SPEEDS.map((value) => (
            <Button
              key={value}
              size="small"
              type={speed === value ? 'primary' : 'default'}
              onClick={() => timeline.setSpeed(value)}
            >
              {`${value}x`}
            </Button>
          ))}
        </Space.Compact>
      </Space>

      <Slider
        style={{ flex: 1, minWidth: 160, margin: '0 4px' }}
        min={0}
        max={sliderMax}
        step={1}
        value={Math.min(cursor, sliderMax)}
        onChange={(value) => timeline.seek(value)}
        disabled={total === 0}
      />

      <Text className="mono" type="secondary" style={{ fontSize: 11.5, minWidth: 78, textAlign: 'right' }}>
        {`${cursor} / ${total} 步`}
      </Text>

      <Button size="small" disabled={cursor <= 0} onClick={timeline.restart}>
        回到开头
      </Button>
    </div>
  );
}
