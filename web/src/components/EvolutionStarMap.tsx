/**
 * EvolutionStarMap —— 进化星图（原「大屏监控」页核心区块）。
 *
 * 由 `pages/monitor/MonitorPage.tsx` 抽取而来，而 MonitorPage（含 pages/monitor/ 目录）
 * 已在合并后整体删除 —— 现在这个组件是「大屏」能力的唯一实现：
 *   - 总览页（`pages/overview/OverviewPage.tsx`）把它作为主视觉区块渲染；
 *   - 路由 `/monitor` 也已删除，旧书签会命中 `*` 兜底规则重定向回首页。
 *
 * 视觉结构：
 *   ┌ 头部：进化星图标题 + 实时统计（运行中 / 已完成 / 累计改善）+ 刷新 / 全屏
 *   ├ 中部：环形仪表盘（成功率 / 平均改善率）| 3D 星球 PlanetSphere | 每任务一个 tab 的事件流
 *   └ 底部：每个运行中任务的进度条
 *
 * 数据链路：
 *   1) useQuery 拉任务列表，10s 轮询兜底（自动发现新任务并加线）；
 *   2) **一条** 聚合 SSE 连接订阅全部运行中任务（`subscribeTasksEvents`）——
 *      旧实现对每个任务单开一条连接，8 个任务 = 8 条长连接，会被 HTTP/1.1 的同域
 *      并发上限（6）排队，表现为部分任务「事件流迟迟不来」；
 *   3) 事件先写入 ref（避免高频 setState），再以 250ms 节流合并进 React state；
 *   4) SSE 失败 / 任务不在后端运行态时，用 getTask 拉历史事件补齐时间线。
 *
 * 事件流交互（本版重点）：
 *   - 每个任务一个 **tab**（任务色圆点 + 任务名 + 当前轮次/环节），tab 内滚动展示该任务
 *     最近 12 条事件；
 *   - **自动轮播**：每 N 秒切下一个 tab（任务数自适应 5s / 3.5s / 2.5s，保证一轮 ≤ 25s），
 *     当前 tab 底部有进度条；
 *   - 手动点 tab → 暂停轮播并显示「▶ 自动轮播」按钮；
 *   - 鼠标悬停星球上某个任务的节点 → 自动跳到该任务的 tab 并暂停轮播，
 *     离开 2s 后自动恢复（避免沿球面移动时反复停顿）。
 */

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { Button, Select, Tooltip } from 'antd';
import {
  FullscreenExitOutlined,
  FullscreenOutlined,
  PlayCircleOutlined,
  RadarChartOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import { api, subscribeTasksEvents } from '../api/client';
import type { AgentEvent, OptimizationTask } from '../api/types';
import {
  STAGES,
  isStage,
  stageIndexOf,
  stageLabelOf,
  type PlanetTask,
} from './PlanetSphere';
import PlanetSphereAuto, {
  isWebGLAvailable,
  readRendererMode,
  writeRendererMode,
  type RendererMode,
} from './PlanetSphereAuto';

export interface EvolutionStarMapProps {
  /** 区块大标题（默认「进化星图 Evolution StarMap」）。 */
  title?: string;
  /** 副标题说明文字。 */
  subtitle?: string;
  /** 中部（星球所在行）的最小高度，用来适配总览页的版面。 */
  middleHeight?: number;
}

/** 终态：不再占用球体上的纬线。 */
const TERMINAL_STATUSES = new Set(['COMPLETED', 'FAILED', 'CANCELLED']);

/** 纬线配色（与主题 chartColors 同族，保证深色底上的可读性）。 */
const RING_PALETTE = ['#38bdf8', '#a78bfa', '#2dd4bf', '#f59e0b', '#f472b6'];

/**
 * 单条聚合 SSE 最多订阅的任务数（与后端 `MaxAggregateTasks` 对齐）。
 *
 * 超出部分仅依赖 10s 轮询刷新状态 —— 与其让浏览器维护几十条长连接，
 * 不如让后台任务安静地跑完。
 */
const MAX_STREAM_TASKS = 16;

/** tab 数量上限：运行中任务优先，其次是已结束但仍保留的 tab。 */
const MAX_TABS = 16;
/** 已结束任务的 tab 保留数量上限（防止长时间挂屏后 tab 无限增长）。 */
const MAX_FINISHED_TABS = 8;
/** 每个 tab 内保留的事件条数。 */
const MAX_TAB_EVENTS = 12;

/** 球体最多承载的纬线数（PlanetSphere 内部按前 N 条绘制）。 */
const MAX_RINGS = 5;

/** 悬停离开后恢复自动轮播的延迟（ms）：避免沿球面移动时反复停顿。 */
const HOVER_RESUME_DELAY = 2000;

/**
 * 轮播停留时间（ms）随任务数自适应。
 *
 * 目标是「一轮不超过约 25 秒」：4 个任务 ×5s=20s；8 个 ×3.5s=28s；
 * 16 个 ×2.5s=40s —— 超过 8 个时人眼本来就无法逐条读完，用更快的节奏保证
 * 每个任务都能被扫到。
 */
function dwellOf(tabCount: number): number {
  if (tabCount <= 1) return 0;
  if (tabCount <= 4) return 5000;
  if (tabCount <= 8) return 3500;
  return 2500;
}

/** Agent role → 事件流配色。 */
const ROLE_COLORS: Record<string, string> = {
  planner: '#a78bfa',
  analyst: '#22d3ee',
  hypothesis: '#f59e0b',
  optimizer: '#3b82f6',
  experiment: '#2dd4bf',
  evaluator: '#22c55e',
  system: '#93a3bd',
};

/** 后端事件额外携带 stage / round（types.ts 的 AgentEvent 尚未覆盖，这里做交叉类型）。 */
type LiveAgentEvent = AgentEvent & { stage?: string; round?: number };

/** 事件流中的一行（已带上任务上下文，便于跨任务混排）。 */
interface FeedEvent {
  key: string;
  taskId: string;
  taskTitle: string;
  role: string;
  stage: string;
  round: number;
  message: string;
  at: string;
  /** 全局递增序号：跨任务排序用（各任务的 seq 独立，不能直接比较）。 */
  order: number;
}

/** 每个任务的实时状态快照。 */
interface LiveEntry {
  stage: string;
  round: number;
  message: string;
  updatedAt: number;
  lastSeq: number;
  events: FeedEvent[];
}

/** 一个事件流 tab（= 一个任务）。 */
interface FeedTab {
  taskId: string;
  title: string;
  color: string;
  stage: string;
  round: number;
  /** 任务已结束（tab 保留，标注「已完成」并且仍参与轮播）。 */
  finished: boolean;
  /** 该任务最近的事件（新 → 旧）。 */
  events: FeedEvent[];
  /** 0..1 进度。 */
  progress: number;
}

/** 已结束任务保留的 tab 元信息（事件仍从 snapshot 取）。 */
interface FinishedTabMeta {
  taskId: string;
  title: string;
  color: string;
}

function clamp01(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.max(0, Math.min(1, value));
}

/** ISO 时间 → HH:MM:SS（解析失败返回占位符）。 */
function formatClock(at: string): string {
  const ts = Date.parse(at);
  if (!Number.isFinite(ts)) return '--:--:--';
  const d = new Date(ts);
  const pad = (n: number): string => String(n).padStart(2, '0');
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

/** 由「当前环节 + 轮次 + 状态」推导进度百分比（0..1）。 */
function progressOf(stage: string, round: number, status: string): number {
  if (status === 'COMPLETED') return 1;
  const idx = stageIndexOf(stage);
  const lastFlowIdx = STAGES.length - 1;
  let value = (idx + 0.55) / lastFlowIdx;
  // 迭代环节随轮次缓慢推进，避免长时间停在同一个百分比
  if (idx === lastFlowIdx - 1) value += Math.min(0.08, Math.max(0, round) * 0.01);
  return clamp01(Math.max(0.03, Math.min(0.99, value)));
}

/** 环形仪表盘（纯 SVG，无第三方依赖）。 */
function Gauge({
  value,
  display,
  label,
  caption,
  color,
}: {
  value: number;
  display: string;
  label: string;
  caption?: string;
  color: string;
}) {
  const radius = 31;
  const circumference = 2 * Math.PI * radius;
  const ratio = clamp01(value);
  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
      <svg width={74} height={74} viewBox="0 0 78 78" style={{ flexShrink: 0 }}>
        <circle cx={39} cy={39} r={radius} fill="none" stroke="#16203a" strokeWidth={7} />
        <circle
          cx={39}
          cy={39}
          r={radius}
          fill="none"
          stroke={color}
          strokeWidth={7}
          strokeLinecap="round"
          strokeDasharray={`${circumference * ratio} ${circumference}`}
          transform="rotate(-90 39 39)"
          style={{ transition: 'stroke-dasharray 600ms ease' }}
        />
        <text
          x={39}
          y={40}
          textAnchor="middle"
          dominantBaseline="middle"
          fontSize={15}
          fontWeight={600}
          fill="#e6edf7"
        >
          {display}
        </text>
      </svg>
      <div style={{ minWidth: 0 }}>
        <div style={{ color: '#93a3bd', fontSize: 12 }}>{label}</div>
        {caption && <div style={{ color: '#64748b', fontSize: 11, marginTop: 3 }}>{caption}</div>}
      </div>
    </div>
  );
}

/** 顶部统计小卡。 */
function StatChip({
  label,
  value,
  unit,
  color,
}: {
  label: string;
  value: string;
  unit?: string;
  color: string;
}) {
  return (
    <div
      style={{
        padding: '6px 12px',
        borderRadius: 10,
        border: '1px solid #1a2540',
        background: 'rgba(13,20,34,0.7)',
        minWidth: 92,
      }}
    >
      <div style={{ fontSize: 11, color: '#93a3bd', whiteSpace: 'nowrap' }}>{label}</div>
      <div
        className="mono"
        style={{ fontSize: 19, fontWeight: 600, color, lineHeight: 1.25, whiteSpace: 'nowrap' }}
      >
        {value}
        {unit && <span style={{ fontSize: 11, color: '#93a3bd', marginLeft: 3 }}>{unit}</span>}
      </div>
    </div>
  );
}

const PANEL_STYLE = {
  background: 'rgba(13, 20, 34, 0.72)',
  border: '1px solid #1a2540',
  borderRadius: 12,
  padding: '12px 14px',
  backdropFilter: 'blur(6px)',
  minHeight: 0,
  // 关键：左右两栏自身滚动，绝不把 grid 行撑高（否则会顶坏中间球体布局）
  maxHeight: '100%',
  overflow: 'auto',
  display: 'flex',
  flexDirection: 'column' as const,
  gap: 10,
};

function panelTitle(text: string, extra?: string) {
  return (
    <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 8 }}>
      <span style={{ fontSize: 12, letterSpacing: 1, color: '#93a3bd', textTransform: 'uppercase' }}>
        {text}
      </span>
      {extra && <span style={{ fontSize: 11, color: '#64748b' }}>{extra}</span>}
    </div>
  );
}

export default function EvolutionStarMap({
  title = '进化星图 Evolution StarMap',
  subtitle = '实时任务星球 · 每条纬线 = 一个运行中任务 · 线上 10 个节点 = 10 个优化环节',
  middleHeight = 380,
}: EvolutionStarMapProps) {
  const navigate = useNavigate();
  const rootRef = useRef<HTMLDivElement>(null);

  // ---- 任务列表（10s 轮询兜底：发现新任务自动加线）----
  const { data, isError, isFetching, refetch } = useQuery({
    queryKey: ['monitor', 'tasks'],
    queryFn: api.listTasks,
    refetchInterval: 10000,
    refetchOnWindowFocus: false,
  });

  const allTasks = useMemo<OptimizationTask[]>(() => data?.tasks ?? [], [data]);
  const activeTasks = useMemo(
    () => allTasks.filter((task) => !TERMINAL_STATUSES.has(task.status)),
    [allTasks],
  );
  const activeIds = useMemo(() => activeTasks.map((task) => task.task_id), [activeTasks]);
  /** 订阅 effect 的依赖键：任务集合不变则不重连 SSE。 */
  const idsKey = activeIds.join('|');

  // ---- 实时状态（ref 持有 + 节流合并进 state）----
  const liveRef = useRef<Map<string, LiveEntry>>(new Map());
  const titlesRef = useRef<Map<string, string>>(new Map());
  const orderRef = useRef(0);
  const [snapshot, setSnapshot] = useState<Record<string, LiveEntry>>({});
  const flushRef = useRef<number | null>(null);
  const streamCloseRef = useRef<(() => void) | null>(null);
  const seededRef = useRef<Set<string>>(new Set());

  const [paused, setPaused] = useState(false);
  const [isFullscreen, setIsFullscreen] = useState(false);
  /** 聚合 SSE 连接状态（用于面板文案，不参与渲染逻辑）。 */
  const [streamOpen, setStreamOpen] = useState(false);

  /**
   * 任务色：**按任务首次出现的顺序**从调色板取色并长期记住。
   *
   * 旧实现是 `RING_PALETTE[任务在「按 updatedAt 排序」后的下标]` —— 排序一变颜色就变，
   * tab 上的任务色圆点会和球体纬线颜色对不上。改成稳定映射后，「同一个任务永远同一个颜色」。
   */
  const colorMapRef = useRef<Map<string, string>>(new Map());
  const colorSeqRef = useRef(0);
  const colorOf = useCallback((taskId: string): string => {
    const cached = colorMapRef.current.get(taskId);
    if (cached) return cached;
    const color = RING_PALETTE[colorSeqRef.current % RING_PALETTE.length];
    colorSeqRef.current += 1;
    colorMapRef.current.set(taskId, color);
    return color;
  }, []);

  // ---- 星球渲染器偏好：auto(WebGL 优先) / gl(强制 three.js) / canvas(强制 2D) ----
  const [rendererMode, setRendererMode] = useState<RendererMode>(() => readRendererMode());
  /** WebGL 是否可用（模块级缓存，只探测一次）：不可用时下拉框只剩 2D 有意义。 */
  const webglReady = useMemo<boolean>(() => isWebGLAvailable(), []);
  /** 切换偏好：写 localStorage + setState；`key={rendererMode}` 负责重新挂载以释放旧上下文。 */
  const changeRendererMode = useCallback((next: RendererMode): void => {
    writeRendererMode(next);
    setRendererMode(next);
  }, []);
  /** 星球实际使用的渲染器（用于头部文案提示）。 */
  const effectiveRenderer =
    !webglReady || rendererMode === 'canvas' ? 'Canvas 2D' : 'three.js / WebGL';

  /** 250ms 节流合并：SSE 高频事件不会引发高频 React 渲染。 */
  const scheduleFlush = useCallback(() => {
    if (flushRef.current !== null) return;
    flushRef.current = window.setTimeout(() => {
      flushRef.current = null;
      const next: Record<string, LiveEntry> = {};
      liveRef.current.forEach((entry, key) => {
        next[key] = entry;
      });
      setSnapshot(next);
    }, 250);
  }, []);

  /** 写入一条事件：维护环节/轮次/摘要，并推入该任务的事件列表。 */
  const applyEvent = useCallback(
    (taskId: string, raw: AgentEvent) => {
      const event = raw as LiveAgentEvent;
      const seq = typeof event.seq === 'number' ? event.seq : 0;
      const prev: LiveEntry = liveRef.current.get(taskId) ?? {
        stage: '',
        round: 0,
        message: '',
        updatedAt: 0,
        lastSeq: 0,
        events: [],
      };
      // SSE 会先重放历史事件，可能与已知 seq 重叠 → 去重
      if (seq > 0 && prev.lastSeq > 0 && seq <= prev.lastSeq) return;

      const stage = event.stage && isStage(event.stage) ? event.stage : prev.stage;
      const round = typeof event.round === 'number' && event.round > 0 ? event.round : prev.round;
      const message = event.message || prev.message;

      orderRef.current += 1;
      const feed: FeedEvent = {
        key: `${taskId}:${seq}:${orderRef.current}`,
        taskId,
        taskTitle: titlesRef.current.get(taskId) ?? taskId,
        role: event.role || 'system',
        stage,
        round,
        message,
        at: event.at || '',
        order: orderRef.current,
      };

      const eventTs = Date.parse(event.at);
      const stamp = Number.isFinite(eventTs) ? eventTs : Date.now();

      liveRef.current.set(taskId, {
        stage,
        round,
        message,
        updatedAt: Math.max(prev.updatedAt, stamp),
        lastSeq: Math.max(prev.lastSeq, seq),
        events: [...prev.events, feed].slice(-MAX_TAB_EVENTS),
      });
      scheduleFlush();
    },
    [scheduleFlush],
  );

  /**
   * 用历史回放接口补齐时间线（每个任务默认只补一次）。
   *
   * force=true 用于「任务结束时」再补一次：最后几条事件可能落在 broker channel
   * 关闭之后，只靠 SSE 会丢掉尾部（applyEvent 会按 seq 去重，重复补是安全的）。
   */
  const seedHistory = useCallback(
    async (taskId: string, force = false) => {
      if (!force && seededRef.current.has(taskId)) return;
      seededRef.current.add(taskId);
      try {
        const task = await api.getTask(taskId);
        const history = (task.events ?? []) as AgentEvent[];
        for (const event of history) applyEvent(taskId, event);
      } catch {
        // 忽略：10s 轮询仍会刷新任务状态，星图不应因单任务失败而报错
      }
    },
    [applyEvent],
  );

  // 任务标题映射（事件流里展示任务名）
  //
  // 注意：**只增不删**。任务结束后会从任务列表里消失，但它的 tab 还要继续显示，
  // 若每次都整体替换映射，已结束任务的标题就会退化成 task_id（"task_xxx"）。
  useEffect(() => {
    const map = titlesRef.current;
    allTasks.forEach((task) => map.set(task.task_id, task.program_name || task.task_id));
  }, [allTasks]);

  // ---- 聚合 SSE 订阅：任务集合变化 → 断开旧连接、按新列表重连 ----
  useEffect(() => {
    const wanted = activeIds.slice(0, MAX_STREAM_TASKS);
    // 先断开旧连接（简单可靠：不做动态订阅，列表一变就重连）
    streamCloseRef.current?.();
    streamCloseRef.current = null;
    setStreamOpen(false);
    if (wanted.length === 0) return undefined;

    const close = subscribeTasksEvents(
      wanted,
      (taskId, event) => applyEvent(taskId, event),
      () => {
        // 整条流失败（服务重启 / 网络抖动）：逐任务走历史回放兜底
        setStreamOpen(false);
        wanted.forEach((taskId) => void seedHistory(taskId));
      },
      {
        onOpen: (info) => {
          setStreamOpen(true);
          // 后端没有运行态的任务：立刻用历史接口补时间线
          info.unavailable.forEach((taskId) => void seedHistory(taskId));
        },
        onTaskClosed: (taskId) => {
          // 任务结束：补一次尾部事件
          void seedHistory(taskId, true);
        },
        onEnd: () => setStreamOpen(false),
      },
    );
    streamCloseRef.current = close;
    return () => {
      close();
      if (streamCloseRef.current === close) streamCloseRef.current = null;
    };
    // 关联闭包中的 activeIds 由 idsKey 保证同步
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [idsKey, applyEvent, seedHistory]);

  // ---- 事件流 tab：已结束任务保留 tab（标注「已完成」）----
  const [finishedTabs, setFinishedTabs] = useState<FinishedTabMeta[]>([]);
  const prevActiveRef = useRef<string[]>([]);
  /** finishedTabs 的同步镜像：同一个 effect 里要立刻用它算「哪些快照可以丢」。 */
  const finishedTabsRef = useRef<FinishedTabMeta[]>([]);

  /**
   * 任务集合变化时：把「刚结束的任务」补成保留 tab，并顺手修剪实时快照。
   *
   * 为什么两件事必须放在**同一个 effect** 里：如果拆成两个 effect（①appends tab
   * ②按 state 修剪 liveRef），React 会在同一轮提交里先跑②而此时 setFinishedTabs
   * 还没生效 —— 刚结束任务的事件会先被当成「无人展示」删掉，导致它的 tab 变成空的。
   * 这里用 ref 镜像 + 同步修剪，顺序是确定的。
   */
  useEffect(() => {
    const prev = prevActiveRef.current;
    const nowSet = new Set(activeIds);
    const dropped = prev.filter((id) => !nowSet.has(id));
    prevActiveRef.current = activeIds;

    let next = finishedTabsRef.current;
    if (dropped.length > 0) {
      const list = [...finishedTabsRef.current];
      dropped.forEach((taskId) => {
        if (list.some((tab) => tab.taskId === taskId)) return;
        const task = allTasks.find((item) => item.task_id === taskId);
        list.push({
          taskId,
          title: task?.program_name || titlesRef.current.get(taskId) || taskId,
          color: colorOf(taskId),
        });
      });
      next = list.slice(-MAX_FINISHED_TABS);
      finishedTabsRef.current = next;
      setFinishedTabs(next);
    }

    // 修剪：只保留「运行中任务 + 保留 tab」对应的快照（防止长时间挂屏后无限增长）
    const alive = new Set<string>(activeIds);
    next.forEach((tab) => alive.add(tab.taskId));
    let removed = false;
    liveRef.current.forEach((_entry, key) => {
      if (!alive.has(key)) {
        liveRef.current.delete(key);
        removed = true;
      }
    });
    if (removed) scheduleFlush();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [idsKey, colorOf, scheduleFlush]);

  // ---- 事件流 tab 列表（运行中任务在前，已结束的在后）----
  const tabs = useMemo<FeedTab[]>(() => {
    const activeSet = new Set(activeIds);
    const list: FeedTab[] = [];

    activeTasks.forEach((task) => {
      const live = snapshot[task.task_id];
      const stage = live?.stage || (isStage(task.status) ? task.status : 'CREATED');
      const round = live?.round ?? 0;
      list.push({
        taskId: task.task_id,
        title: task.program_name || task.task_id,
        color: colorOf(task.task_id),
        stage,
        round,
        finished: false,
        events: live ? [...live.events].reverse() : [],
        progress: progressOf(stage, round, task.status),
      });
    });

    finishedTabs.forEach((meta) => {
      if (activeSet.has(meta.taskId)) return;
      const live = snapshot[meta.taskId];
      const stage = live?.stage || 'COMPLETED';
      list.push({
        taskId: meta.taskId,
        title: meta.title,
        color: meta.color,
        stage,
        round: live?.round ?? 0,
        finished: true,
        events: live ? [...live.events].reverse() : [],
        progress: 1,
      });
    });

    return list.slice(0, MAX_TABS);
  }, [activeIds, activeTasks, colorOf, finishedTabs, snapshot]);

  // ---- 轮播状态 ----
  const [activeTabId, setActiveTabId] = useState<string | null>(null);
  const [autoPlay, setAutoPlay] = useState(true);
  const [hoverTaskId, setHoverTaskId] = useState<string | null>(null);
  const manualPausedRef = useRef(false);
  const tabsRef = useRef<FeedTab[]>(tabs);
  const progressRef = useRef<HTMLSpanElement | null>(null);
  const tabsScrollRef = useRef<HTMLDivElement | null>(null);
  const hoverResumeTimerRef = useRef<number | null>(null);

  const tabCount = tabs.length;
  const dwellMs = dwellOf(tabCount);

  useEffect(() => {
    tabsRef.current = tabs;
  }, [tabs]);

  // activeTabId 必须始终指向一个存在的 tab（任务结束后 tab 被挤出上限时自动回退）
  useEffect(() => {
    if (tabs.length === 0) {
      if (activeTabId !== null) setActiveTabId(null);
      return;
    }
    if (!activeTabId || !tabs.some((tab) => tab.taskId === activeTabId)) {
      setActiveTabId(tabs[0].taskId);
    }
  }, [tabs, activeTabId]);

  /** 切到下一个 / 上一个 tab（循环）。 */
  const advanceTab = useCallback((direction: 1 | -1): void => {
    const list = tabsRef.current;
    if (list.length <= 1) return;
    setActiveTabId((current) => {
      const index = list.findIndex((tab) => tab.taskId === current);
      const base = index < 0 ? 0 : index;
      const next = (base + direction + list.length) % list.length;
      return list[next].taskId;
    });
  }, []);

  /**
   * 轮播主循环：rAF 直接写进度条 DOM（不触发 React 渲染），到点切 tab。
   *
   * 之所以不用 setInterval：进度条需要平滑动画，setState 驱动会让整个星图区块
   * 每帧重渲染（包含 3D 星球容器），得不偿失。
   */
  useEffect(() => {
    if (!autoPlay || tabCount <= 1 || !activeTabId) {
      if (progressRef.current) progressRef.current.style.transform = 'scaleX(0)';
      return undefined;
    }
    let raf = 0;
    let startedAt = 0;
    const step = (now: number): void => {
      if (startedAt === 0) startedAt = now;
      const ratio = Math.min(1, (now - startedAt) / dwellMs);
      if (progressRef.current) progressRef.current.style.transform = `scaleX(${ratio})`;
      if (ratio >= 1) {
        // 切换后 activeTabId 变化 → 本 effect 重启，进度条从 0 开始
        advanceTab(1);
        return;
      }
      raf = window.requestAnimationFrame(step);
    };
    raf = window.requestAnimationFrame(step);
    return () => window.cancelAnimationFrame(raf);
  }, [autoPlay, tabCount, dwellMs, activeTabId, advanceTab]);

  /** 手动点 tab：暂停轮播，并记住「是用户主动暂停的」。 */
  const selectTab = useCallback((taskId: string): void => {
    manualPausedRef.current = true;
    setAutoPlay(false);
    setActiveTabId(taskId);
    if (hoverResumeTimerRef.current !== null) {
      window.clearTimeout(hoverResumeTimerRef.current);
      hoverResumeTimerRef.current = null;
    }
  }, []);

  /** 「▶ 自动轮播」按钮：清除手动暂停标记并恢复轮播。 */
  const resumeAutoPlay = useCallback((): void => {
    manualPausedRef.current = false;
    setAutoPlay(true);
  }, []);

  /**
   * 星球悬停联动：悬停某任务 → 跳到该任务 tab 并暂停；离开 2s 后恢复。
   *
   * 只有「因悬停暂停」才自动恢复 —— 用户手动点 tab 暂停的意图优先，
   * 不能被一次鼠标划过就悄悄改回来。
   */
  const handleHoverTask = useCallback((taskId: string | null): void => {
    setHoverTaskId(taskId);
    if (hoverResumeTimerRef.current !== null) {
      window.clearTimeout(hoverResumeTimerRef.current);
      hoverResumeTimerRef.current = null;
    }
    if (taskId) {
      if (tabsRef.current.some((tab) => tab.taskId === taskId)) setActiveTabId(taskId);
      if (!manualPausedRef.current) setAutoPlay(false);
      return;
    }
    if (manualPausedRef.current) return;
    hoverResumeTimerRef.current = window.setTimeout(() => {
      hoverResumeTimerRef.current = null;
      if (!manualPausedRef.current) setAutoPlay(true);
    }, HOVER_RESUME_DELAY);
  }, []);

  // 当前 tab 滚动到可视区（tab 多于一屏时，轮播切走的 tab 要能被看到）
  useEffect(() => {
    const container = tabsScrollRef.current;
    if (!container || !activeTabId) return;
    const nodes = Array.from(container.querySelectorAll<HTMLElement>('[data-tab-id]'));
    const target = nodes.find((node) => node.dataset['tabId'] === activeTabId);
    if (!target) return;
    const left = target.offsetLeft;
    const right = left + target.offsetWidth;
    if (left < container.scrollLeft) {
      container.scrollLeft = Math.max(0, left - 6);
    } else if (right > container.scrollLeft + container.clientWidth) {
      container.scrollLeft = right - container.clientWidth + 6;
    }
  }, [activeTabId]);

  // 卸载：关连接 + 清定时器（避免内存/连接泄漏）
  useEffect(() => {
    return () => {
      streamCloseRef.current?.();
      streamCloseRef.current = null;
      if (flushRef.current !== null) {
        window.clearTimeout(flushRef.current);
        flushRef.current = null;
      }
      if (hoverResumeTimerRef.current !== null) {
        window.clearTimeout(hoverResumeTimerRef.current);
        hoverResumeTimerRef.current = null;
      }
    };
  }, []);

  // 全屏状态同步（用户按 ESC 退出时按钮状态要跟着变）
  useEffect(() => {
    const onChange = (): void => setIsFullscreen(Boolean(document.fullscreenElement));
    document.addEventListener('fullscreenchange', onChange);
    return () => document.removeEventListener('fullscreenchange', onChange);
  }, []);

  /**
   * 全屏：直接对星图容器请求全屏（而不是 documentElement）。
   * 好处是进入全屏后星球 + 仪表 + 事件流 + 进度占满屏幕，符合「大屏」的观感，
   * 且不影响总览页其它区块的滚动位置。
   */
  const toggleFullscreen = useCallback((): void => {
    if (!document.fullscreenElement) {
      const el = rootRef.current;
      if (!el) return;
      const request = el.requestFullscreen;
      if (typeof request === 'function') {
        void Promise.resolve(request.call(el)).catch(() => undefined);
      }
    } else {
      void Promise.resolve(document.exitFullscreen()).catch(() => undefined);
    }
  }, []);

  // ---- 派生：球体数据 ----
  const planetTasks = useMemo<PlanetTask[]>(() => {
    const rows = activeTasks.map((task) => {
      const live = snapshot[task.task_id];
      const terminal = TERMINAL_STATUSES.has(task.status);
      const stage = terminal ? task.status : live?.stage || (isStage(task.status) ? task.status : 'CREATED');
      const startedTs = Date.parse(task.started_at);
      return {
        taskId: task.task_id,
        title: task.program_name || task.task_id,
        stage,
        round: live?.round ?? 0,
        message: live?.message || '等待 Agent 事件…',
        progress: progressOf(stage, live?.round ?? 0, task.status),
        color: colorOf(task.task_id),
        updatedAt: live?.updatedAt ?? (Number.isFinite(startedTs) ? startedTs : 0),
        finished: task.status === 'COMPLETED',
      };
    });
    // 最近活跃的排前面：球体只承载前 5 条线，保证「热」任务优先上榜
    return rows.sort((a, b) => b.updatedAt - a.updatedAt);
  }, [activeTasks, snapshot, colorOf]);

  // ---- 派生：统计 ----
  const stats = useMemo(() => {
    const completed = allTasks.filter((task) => task.status === 'COMPLETED').length;
    const failed = allTasks.filter((task) => task.status === 'FAILED').length;
    const improvements: number[] = [];
    allTasks.forEach((task) => {
      const report = task.report;
      if (!report?.improvement) return;
      Object.values(report.improvement).forEach((value) => {
        if (typeof value === 'number' && Number.isFinite(value)) improvements.push(value);
      });
    });
    const avgImprovement = improvements.length
      ? improvements.reduce((sum, value) => sum + value, 0) / improvements.length
      : 0;
    const settled = completed + failed;
    return {
      running: activeTasks.length,
      completed,
      failed,
      total: allTasks.length,
      avgImprovement,
      successRate: settled > 0 ? completed / settled : 0,
      measured: improvements.length,
    };
  }, [activeTasks.length, allTasks]);

  /** 实时事件总量（用于左侧「实时吞吐」提示）。 */
  const eventTotal = useMemo(() => {
    let total = 0;
    Object.values(snapshot).forEach((entry) => {
      total += entry.events.length;
    });
    return total;
  }, [snapshot]);

  const activeTab = useMemo<FeedTab | null>(() => {
    if (tabs.length === 0) return null;
    const found = tabs.find((tab) => tab.taskId === activeTabId);
    return found ?? tabs[0];
  }, [tabs, activeTabId]);

  /** 订阅连接数（用于面板文案展示「1 条连接 vs N 个任务」）。 */
  const subscribedCount = Math.min(activeIds.length, MAX_STREAM_TASKS);

  return (
    <div
      ref={rootRef}
      style={{
        display: 'flex',
        flexDirection: 'column',
        gap: 12,
        padding: '12px 14px',
        borderRadius: 16,
        border: '1px solid #1a2540',
        overflow: 'auto',
        background:
          'radial-gradient(1200px 600px at 50% -10%, #14213c 0%, #0b1120 45%, #070b14 100%)',
        position: 'relative',
        // 全屏时铺满视口；嵌入总览页时随内容高度自然伸展
        height: isFullscreen ? '100vh' : undefined,
        minHeight: isFullscreen ? undefined : 560,
        boxShadow: 'inset 0 0 90px rgba(29, 78, 216, 0.12)',
      }}
    >
      <style>{`
        @keyframes starMapGlint { 0% { transform: translateX(-120%); } 100% { transform: translateX(320%); } }
        @keyframes starMapLive { 0%, 100% { opacity: 1; transform: scale(1); } 50% { opacity: 0.35; transform: scale(0.86); } }
        .starmap-glint { animation: starMapGlint 2.8s linear infinite; }
        .starmap-live { animation: starMapLive 1.5s ease-in-out infinite; }
        .starmap-tabs::-webkit-scrollbar { height: 4px; }
        .starmap-tabs::-webkit-scrollbar-thumb { background: #1e3a5f; border-radius: 2px; }
        .starmap-feed::-webkit-scrollbar { width: 4px; }
        .starmap-feed::-webkit-scrollbar-thumb { background: #1e3a5f; border-radius: 2px; }
        @media (max-width: 1180px) {
          .starmap-grid { grid-template-columns: 1fr !important; }
        }
      `}</style>

      {/* ---------- 顶部：标题 + 实时统计 ---------- */}
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 16,
          flexWrap: 'wrap',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
          <div
            style={{
              width: 38,
              height: 38,
              borderRadius: 10,
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              background: 'linear-gradient(135deg,#1d4ed8,#0ea5e9)',
              boxShadow: '0 0 18px rgba(56,189,248,0.35)',
              flexShrink: 0,
            }}
          >
            <RadarChartOutlined style={{ fontSize: 20, color: '#e6f6ff' }} />
          </div>
          <div>
            <div
              style={{
                fontSize: 19,
                fontWeight: 600,
                color: '#e6edf7',
                letterSpacing: 0.4,
                display: 'flex',
                alignItems: 'baseline',
                gap: 8,
                flexWrap: 'wrap',
              }}
            >
              <span>{title}</span>
              <span style={{ fontSize: 11, color: '#475569', letterSpacing: 2 }}>EVOLUTION</span>
            </div>
            <div style={{ fontSize: 12, color: '#64748b' }}>
              {subtitle}
              {isError ? ' · 事件通道异常，正在重试' : ''}
            </div>
          </div>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
          <StatChip label="运行中" value={String(stats.running)} unit="个" color="#38bdf8" />
          <StatChip label="已完成" value={String(stats.completed)} unit="个" color="#22c55e" />
          <StatChip
            label="累计改善"
            value={`${stats.avgImprovement >= 0 ? '+' : ''}${(stats.avgImprovement * 100).toFixed(1)}`}
            unit="%"
            color={stats.avgImprovement >= 0 ? '#2dd4bf' : '#ef4444'}
          />
          <Tooltip title="立即刷新任务列表">
            <Button
              size="small"
              icon={<ReloadOutlined spin={isFetching} />}
              onClick={() => void refetch()}
            />
          </Tooltip>
          <Tooltip
            title={
              webglReady
                ? `星球渲染器（当前：${effectiveRenderer}）· 切换后立即生效`
                : '当前浏览器/设备不支持 WebGL，星球固定使用 Canvas 2D'
            }
          >
            <Select<RendererMode>
              size="small"
              value={rendererMode}
              onChange={changeRendererMode}
              style={{ width: 108 }}
              popupMatchSelectWidth={false}
              options={[
                { value: 'auto', label: '渲染器: 自动' },
                { value: 'gl', label: '渲染器: 3D', disabled: !webglReady },
                { value: 'canvas', label: '渲染器: 2D' },
              ]}
            />
          </Tooltip>
          <Tooltip title={isFullscreen ? '退出全屏' : '全屏展示星图'}>
            <Button
              size="small"
              icon={isFullscreen ? <FullscreenExitOutlined /> : <FullscreenOutlined />}
              onClick={toggleFullscreen}
            >
              {isFullscreen ? '退出全屏' : '全屏'}
            </Button>
          </Tooltip>
        </div>
      </div>

      {/* ---------- 中部：仪表盘 | 星球 | 事件流 ---------- */}
      <div
        className="starmap-grid"
        style={{
          display: 'grid',
          gridTemplateColumns: '210px minmax(320px, 1fr) 306px',
          // 行高：嵌入总览页时固定（避免被事件流内容撑高破坏 canvas 尺寸）；
          // 全屏时改为 1fr 撑满视口，否则底部会空出一大片。
          gridTemplateRows: isFullscreen ? 'minmax(0, 1fr)' : `${middleHeight}px`,
          gridAutoRows: isFullscreen ? 'minmax(0, 1fr)' : `${middleHeight}px`,
          alignItems: 'stretch',
          gap: 12,
          flex: isFullscreen ? '1 1 auto' : 'none',
          minHeight: isFullscreen ? 0 : middleHeight,
        }}
      >
        {/* 左：环形仪表盘 */}
        <div style={PANEL_STYLE}>
          {panelTitle('平台指标', `${stats.total} 个任务`)}
          <Gauge
            value={stats.successRate}
            display={`${Math.round(stats.successRate * 100)}%`}
            label="任务成功率"
            caption={`完成 ${stats.completed} · 失败 ${stats.failed}`}
            color="#22c55e"
          />
          <div style={{ height: 1, background: '#1a2540' }} />
          <Gauge
            value={Math.min(1, Math.abs(stats.avgImprovement))}
            display={`${stats.avgImprovement >= 0 ? '+' : ''}${(stats.avgImprovement * 100).toFixed(1)}%`}
            label="平均改善率"
            caption={stats.measured > 0 ? `基于 ${stats.measured} 项指标` : '等待首批评估结果'}
            color="#38bdf8"
          />
          <div style={{ height: 1, background: '#1a2540' }} />
          <div style={{ display: 'flex', flexDirection: 'column', gap: 6, fontSize: 11, color: '#93a3bd' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between' }}>
              <span>实时事件缓冲</span>
              <span className="mono" style={{ color: '#e2e8f0' }}>
                {eventTotal}
              </span>
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between' }}>
              <span>已接入任务线</span>
              <span className="mono" style={{ color: '#e2e8f0' }}>
                {Math.min(stats.running, MAX_RINGS)}/{stats.running}
              </span>
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between' }}>
              <span>SSE 连接</span>
              <span className="mono" style={{ color: streamOpen ? '#22c55e' : '#64748b' }}>
                {subscribedCount > 0 ? '1' : '0'}
                <span style={{ color: '#475569' }}> / {subscribedCount} 任务</span>
              </span>
            </div>
            <div style={{ display: 'flex', justifyContent: 'space-between' }}>
              <span>当前环节</span>
              <span style={{ color: planetTasks[0]?.color ?? '#64748b' }}>
                {planetTasks[0] ? stageLabelOf(planetTasks[0].stage) : '待命'}
              </span>
            </div>
          </div>
        </div>

        {/* 中：星球 */}
        <div
          data-rsi-hover-task={hoverTaskId ?? ''}
          style={{
            position: 'relative',
            border: '1px solid #1a2540',
            borderRadius: 14,
            background: 'rgba(8, 13, 24, 0.55)',
            boxShadow: 'inset 0 0 90px rgba(29, 78, 216, 0.16)',
            // 高度：全屏时撑满所在 grid 行（1fr 已由父容器分配）；嵌入时固定 middleHeight。
            height: isFullscreen ? '100%' : middleHeight,
            minHeight: isFullscreen ? 0 : 340,
            overflow: 'hidden',
          }}
        >
          <PlanetSphereAuto
            key={rendererMode}
            tasks={planetTasks}
            paused={paused}
            onTogglePause={() => setPaused((value) => !value)}
            onSelectTask={(taskId) => navigate(`/optimization/tasks/${taskId}`)}
            onHoverTask={handleHoverTask}
          />
        </div>

        {/* 右：实时事件流（每任务一个 tab + 自动轮播） */}
        <div style={PANEL_STYLE} data-rsi-feed-panel="1">
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 8,
              minHeight: 20,
            }}
          >
            <span
              style={{
                fontSize: 12,
                letterSpacing: 1,
                color: '#93a3bd',
                textTransform: 'uppercase',
                whiteSpace: 'nowrap',
              }}
            >
              实时事件流
            </span>
            <span style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              <span style={{ fontSize: 11, color: '#64748b', whiteSpace: 'nowrap' }}>
                {tabs.length} 任务 · 1 连接
              </span>
              {!autoPlay && tabs.length > 1 && (
                <Button
                  size="small"
                  type="text"
                  data-rsi-resume="1"
                  icon={<PlayCircleOutlined />}
                  onClick={resumeAutoPlay}
                  style={{ color: '#38bdf8', fontSize: 11, height: 20, padding: '0 4px' }}
                >
                  自动轮播
                </Button>
              )}
            </span>
          </div>

          {tabs.length === 0 ? (
            <div style={{ fontSize: 12, color: '#64748b', lineHeight: 1.8 }}>
              暂无 Agent 事件。
              <br />
              启动一个优化任务后，这里会为每个任务生成一个 tab，滚动显示 planner / analyst /
              hypothesis / optimizer / experiment / evaluator 的实时产出。
            </div>
          ) : (
            <>
              {/* tab 条 */}
              <div
                ref={tabsScrollRef}
                className="starmap-tabs"
                data-rsi-tabs="1"
                style={{
                  display: 'flex',
                  gap: 6,
                  overflowX: 'auto',
                  overflowY: 'hidden',
                  paddingBottom: 3,
                  flex: 'none',
                }}
              >
                {tabs.map((tab) => {
                  const isActive = activeTab?.taskId === tab.taskId;
                  return (
                    <button
                      key={tab.taskId}
                      type="button"
                      data-tab-id={tab.taskId}
                      data-rsi-tab="1"
                      data-rsi-tab-active={isActive ? '1' : '0'}
                      data-rsi-tab-finished={tab.finished ? '1' : '0'}
                      onClick={() => selectTab(tab.taskId)}
                      title={`${tab.title} · ${tab.finished ? '已完成' : stageLabelOf(tab.stage)}`}
                      style={{
                        position: 'relative',
                        flex: '0 0 auto',
                        display: 'flex',
                        alignItems: 'center',
                        gap: 6,
                        padding: '4px 9px 5px',
                        borderRadius: 8,
                        border: `1px solid ${isActive ? tab.color : '#1a2540'}`,
                        background: isActive ? `${tab.color}22` : 'rgba(9, 15, 26, 0.7)',
                        cursor: 'pointer',
                        minWidth: 84,
                        maxWidth: 168,
                        overflow: 'hidden',
                        transition: 'border-color .2s, background .2s',
                        outline: 'none',
                      }}
                    >
                      <span
                        style={{
                          width: 6,
                          height: 6,
                          borderRadius: '50%',
                          background: tab.color,
                          boxShadow: `0 0 6px ${tab.color}`,
                          flexShrink: 0,
                          opacity: tab.finished ? 0.55 : 1,
                        }}
                      />
                      <span
                        style={{
                          display: 'flex',
                          flexDirection: 'column',
                          alignItems: 'flex-start',
                          gap: 1,
                          minWidth: 0,
                          flex: 1,
                        }}
                      >
                        <span
                          style={{
                            fontSize: 11,
                            fontWeight: isActive ? 600 : 500,
                            color: isActive ? '#e6edf7' : '#93a3bd',
                            maxWidth: '100%',
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                            whiteSpace: 'nowrap',
                          }}
                        >
                          {tab.title}
                        </span>
                        <span
                          className="mono"
                          style={{
                            fontSize: 10,
                            color: tab.finished ? '#22c55e' : isActive ? tab.color : '#64748b',
                            whiteSpace: 'nowrap',
                            maxWidth: '100%',
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                          }}
                        >
                          {tab.finished
                            ? '已完成'
                            : `${tab.round > 0 ? `第 ${tab.round} 轮 · ` : ''}${stageLabelOf(tab.stage)}`}
                        </span>
                      </span>
                      {/* 进度条：仅当前 tab 显示（rAF 直接写 transform） */}
                      {isActive && tabs.length > 1 && (
                        <span
                          style={{
                            position: 'absolute',
                            left: 0,
                            right: 0,
                            bottom: 0,
                            height: 2,
                            background: 'rgba(30,58,95,0.6)',
                          }}
                        >
                          <span
                            ref={progressRef}
                            data-rsi-tab-progress="1"
                            style={{
                              display: 'block',
                              height: '100%',
                              width: '100%',
                              background: tab.color,
                              transform: 'scaleX(0)',
                              transformOrigin: 'left center',
                              boxShadow: `0 0 8px ${tab.color}`,
                            }}
                          />
                        </span>
                      )}
                    </button>
                  );
                })}
              </div>

              {/* 当前 tab 的事件列表 */}
              {activeTab && (
                <div
                  className="starmap-feed"
                  data-rsi-feed-list="1"
                  data-rsi-feed-task={activeTab.taskId}
                  style={{
                    flex: 1,
                    minHeight: 0,
                    overflowY: 'auto',
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 7,
                    paddingRight: 2,
                  }}
                >
                  {activeTab.events.length === 0 ? (
                    <div style={{ fontSize: 12, color: '#64748b', lineHeight: 1.7 }}>
                      该任务暂无事件，等待 Agent 上报…
                    </div>
                  ) : (
                    activeTab.events.map((item, index) => {
                      const color = ROLE_COLORS[item.role] ?? ROLE_COLORS.system;
                      return (
                        <div
                          key={item.key}
                          data-rsi-feed-row="1"
                          style={{
                            display: 'flex',
                            gap: 8,
                            paddingBottom: 7,
                            borderBottom:
                              index === activeTab.events.length - 1 ? 'none' : '1px solid #16203a',
                            opacity: 1 - index * 0.06,
                          }}
                        >
                          <span
                            className={index === 0 ? 'starmap-live' : undefined}
                            style={{
                              width: 6,
                              height: 6,
                              borderRadius: '50%',
                              background: color,
                              boxShadow: `0 0 6px ${color}`,
                              marginTop: 6,
                              flexShrink: 0,
                            }}
                          />
                          <div style={{ minWidth: 0, flex: 1 }}>
                            <div
                              style={{
                                display: 'flex',
                                alignItems: 'center',
                                gap: 6,
                                fontSize: 11,
                                color: '#64748b',
                              }}
                            >
                              <span style={{ color }}>{item.role}</span>
                              {item.round > 0 && <span className="mono">R{item.round}</span>}
                              <span className="mono" style={{ marginLeft: 'auto' }}>
                                {formatClock(item.at)}
                              </span>
                            </div>
                            <div
                              style={{
                                fontSize: 12,
                                color: '#cbd5e1',
                                lineHeight: 1.5,
                                marginTop: 2,
                                display: '-webkit-box',
                                WebkitLineClamp: 2,
                                WebkitBoxOrient: 'vertical',
                                overflow: 'hidden',
                              }}
                              title={item.message}
                            >
                              {item.message}
                            </div>
                            {item.stage && (
                              <div style={{ fontSize: 10, color: '#475569', marginTop: 2 }}>
                                {stageLabelOf(item.stage)}
                              </div>
                            )}
                          </div>
                        </div>
                      );
                    })
                  )}
                </div>
              )}
            </>
          )}
        </div>
      </div>

      {/* ---------- 底部：任务进度 ---------- */}
      <div style={{ ...PANEL_STYLE, flex: 'none' }}>
        {panelTitle('任务进度', paused ? '自转已暂停' : '球体自转中 · 20s/圈')}
        {planetTasks.length === 0 ? (
          <div style={{ fontSize: 12, color: '#64748b', padding: '6px 0' }}>
            暂无运行中任务。进入「优化 Optimization → 任务 Tasks」新建一个任务，它会立即在球体上生成一条纬线。
          </div>
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {planetTasks.map((task) => {
              const percent = Math.round(task.progress * 100);
              return (
                <div
                  key={task.taskId}
                  onClick={() => navigate(`/optimization/tasks/${task.taskId}`)}
                  title={`${task.title} · ${stageLabelOf(task.stage)} · ${percent}%`}
                  style={{
                    display: 'grid',
                    gridTemplateColumns: '170px 62px 92px minmax(90px, 1fr) 44px',
                    alignItems: 'center',
                    gap: 10,
                    fontSize: 12,
                    color: '#cbd5e1',
                    cursor: 'pointer',
                  }}
                >
                  <span style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
                    <span
                      style={{
                        width: 6,
                        height: 6,
                        borderRadius: '50%',
                        background: task.color,
                        boxShadow: `0 0 6px ${task.color}`,
                        flexShrink: 0,
                      }}
                    />
                    <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                      {task.title}
                    </span>
                  </span>
                  <span className="mono" style={{ color: task.round > 0 ? '#e2e8f0' : '#475569' }}>
                    {task.round > 0 ? `第 ${task.round} 轮` : '—'}
                  </span>
                  <span style={{ color: task.color, whiteSpace: 'nowrap', overflow: 'hidden' }}>
                    {stageLabelOf(task.stage)}
                  </span>
                  <span
                    style={{
                      position: 'relative',
                      height: 6,
                      borderRadius: 4,
                      background: '#16203a',
                      overflow: 'hidden',
                    }}
                  >
                    <span
                      style={{
                        position: 'absolute',
                        inset: 0,
                        width: `${percent}%`,
                        borderRadius: 4,
                        background: `linear-gradient(90deg, ${task.color}66, ${task.color})`,
                        transition: 'width 500ms ease',
                      }}
                    />
                    <span
                      className="starmap-glint"
                      style={{
                        position: 'absolute',
                        top: 0,
                        bottom: 0,
                        width: '24%',
                        background:
                          'linear-gradient(90deg, rgba(255,255,255,0) 0%, rgba(255,255,255,0.45) 50%, rgba(255,255,255,0) 100%)',
                      }}
                    />
                  </span>
                  <span className="mono" style={{ textAlign: 'right', color: '#93a3bd' }}>
                    {percent}%
                  </span>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
