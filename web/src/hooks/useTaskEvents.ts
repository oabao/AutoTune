/**
 * 任务 Agent 事件时间线 + 回放状态（进化可视化数据源）。
 *
 * 两个数据源被合并成「一根」按 seq 升序的事件时间线：
 *
 *   1. `GET /api/v1/tasks/{id}/events` —— 落库的历史事实（刷新页面 / 任务结束后回放）。
 *      响应信封：`{ task_id, source: "db"|"memory", count, events: AgentEvent[] }`。
 *   2. SSE `GET /api/v1/optimization/tasks/{id}/events` —— 运行中任务的实时增量。
 *      该通道会先补发一遍内存态历史，因此必须按 seq 去重（见 mergeEvents）。
 *
 * 时间线之上叠加一个「回放游标」cursor：visibleEvents = events.slice(0, cursor)。
 * 圆环节点状态、气泡、中心轮次全部由 visibleEvents 派生 —— 拖动游标即可重建任意时刻的画面。
 */

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { subscribeTaskEvents } from '../api/client';
import { getToken } from '../auth/auth';

const API_BASE = '/api/v1';

/** 动画偏好持久化 key（性能开关）。 */
export const ANIMATE_STORAGE_KEY = 'rsi.viz.animate';

/** 单步回放的基准间隔（1x 速度，毫秒）。 */
const BASE_STEP_MS = 720;

/** 回放速度倍率。 */
export type ReplaySpeed = 1 | 2 | 4;

/**
 * 前端消费的事件结构。
 *
 * 独立声明而不 `extends AgentEvent`：后端 AgentEvent 的 `stage` / `round` 为 omitempty，
 * 而 `api/types.ts` 里的 AgentEvent 尚未收敛这两个字段。独立声明让本模块可以先行消费，
 * 且结构兼容（`AgentEvent` 可无痛赋值给 `RingEvent`），待 types.ts 补齐后可无缝互换，
 * 也不会因为对方加字段而破坏构建。
 */
export interface RingEvent {
  /** 单调递增序号，用于去重与排序。 */
  seq: number;
  /** 产出该事件的 Agent 角色（planner / analyst / optimizer / experiment / evaluator …）。 */
  role: string;
  /** 事件类型：status / finding / hypothesis / candidate / experiment / evaluation。 */
  type: string;
  /** 所属流水线阶段；缺省表示后端未标注。 */
  stage?: string;
  /** 自回归轮次：0 / 缺省 = 非轮次阶段，>0 = 第 N 轮。 */
  round?: number;
  /** 人类可读描述。 */
  message: string;
  /** 事件时间（RFC3339）。 */
  at: string;
}

/** useTaskEvents 的可选参数。 */
export interface UseTaskEventsOptions {
  /** 是否订阅 SSE 实时增量（任务处于终态时应为 false）。 */
  live?: boolean;
  /** 兜底事件源（Task.events）：历史 API 无数据时使用（旧任务 / 事件未落库）。 */
  fallbackEvents?: RingEvent[];
}

/** useTaskEvents 的返回值：时间线 + 回放控制器。 */
export interface TaskEventTimeline {
  /** 全量事件时间线（按 seq 升序）。 */
  events: RingEvent[];
  /** 当前回放位置已「重放」的事件（= events.slice(0, cursor)）。 */
  visibleEvents: RingEvent[];
  /** 回放游标：已重放的事件条数。 */
  cursor: number;
  /** 时间线总事件数。 */
  total: number;
  /** 游标是否已到末尾（末尾 = 跟随最新状态）。 */
  atEnd: boolean;
  /** 是否正在自动播放。 */
  playing: boolean;
  /** 播放速度倍率。 */
  speed: ReplaySpeed;
  /** SSE 是否在线。 */
  live: boolean;
  /** 历史时间线是否加载中。 */
  loading: boolean;
  /** 历史时间线加载错误（SSE 错误不在此列）。 */
  error: string | null;
  /** 时间线来源：db / memory / snapshot(前端兜底)。 */
  source: string;
  /** 开始播放；已在末尾时自动从头开始。 */
  play: () => void;
  /** 暂停播放。 */
  pause: () => void;
  /** 播放 / 暂停切换。 */
  togglePlay: () => void;
  /** 前进一步（会暂停播放）。 */
  stepForward: () => void;
  /** 后退一步（会暂停播放）。 */
  stepBack: () => void;
  /** 跳到任意时刻（0 = 空状态，total = 最终状态），会暂停播放。 */
  seek: (cursor: number) => void;
  /** 设置播放速度。 */
  setSpeed: (speed: ReplaySpeed) => void;
  /** 回到开头（暂停 + 游标归零）。 */
  restart: () => void;
}

/**
 * 拉取任务历史事件时间线。
 *
 * @param taskId 任务 ID。
 * @param since 只取 seq > since 的事件（0 / 缺省 = 全量）。
 */
async function fetchEventHistory(
  taskId: string,
  since = 0,
): Promise<{ events: RingEvent[]; source: string }> {
  const headers: Record<string, string> = { Accept: 'application/json' };
  const token = getToken();
  if (token) headers.Authorization = `Bearer ${token}`;

  const qs = since > 0 ? `?since=${since}` : '';
  const res = await fetch(`${API_BASE}/tasks/${encodeURIComponent(taskId)}/events${qs}`, { headers });
  if (!res.ok) {
    let detail = `${res.status} ${res.statusText}`;
    try {
      const body = (await res.json()) as { error?: string };
      if (body?.error) detail = body.error;
    } catch {
      // 非 JSON 错误体，保留状态文案。
    }
    throw new Error(detail);
  }
  const data = (await res.json()) as { events?: RingEvent[]; source?: string };
  return { events: data.events ?? [], source: data.source ?? 'db' };
}

/**
 * 合并两段时间线：按 seq 去重后升序排列。
 *
 * SSE 通道会在建立连接时先补发一遍内存态历史，与历史 API 的内容重叠，
 * 故必须按 seq 去重；返回原数组引用可让 React 跳过无变化的重渲染。
 */
function mergeEvents(prev: RingEvent[], incoming: RingEvent[]): RingEvent[] {
  if (incoming.length === 0) return prev;
  const seen = new Set<number>();
  for (const e of prev) {
    if (e.seq > 0) seen.add(e.seq);
  }
  let changed = false;
  const out = prev.slice();
  for (const e of incoming) {
    if (e.seq > 0 && seen.has(e.seq)) continue;
    if (e.seq > 0) seen.add(e.seq);
    out.push(e);
    changed = true;
  }
  if (!changed) return prev;
  out.sort((a, b) => a.seq - b.seq);
  return out;
}

/**
 * 订阅任务事件并维护回放状态。
 *
 * @param taskId 任务 ID；空串表示尚未拿到路由参数（不发起请求）。
 * @param options live / fallbackEvents，见 UseTaskEventsOptions。
 */
export function useTaskEvents(
  taskId: string,
  options: UseTaskEventsOptions = {},
): TaskEventTimeline {
  const { live: liveEnabled = false, fallbackEvents } = options;

  const [events, setEvents] = useState<RingEvent[]>([]);
  const [cursor, setCursor] = useState(0);
  const [playing, setPlaying] = useState(false);
  const [speed, setSpeedState] = useState<ReplaySpeed>(1);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [source, setSource] = useState('db');
  const [live, setLive] = useState(false);

  /** 游标是否自动跟随时间线末尾（新事件到达时自动前进）。 */
  const followRef = useRef(true);
  /** 时间线总长度的镜像，供回调内读取（避免把 events.length 塞进依赖）。 */
  const totalRef = useRef(0);
  /** 是否已经用过前端兜底事件源，避免重复注入。 */
  const fallbackUsedRef = useRef(false);

  // ---- 1. 加载历史时间线 ----
  useEffect(() => {
    if (!taskId) return;
    let cancelled = false;
    fallbackUsedRef.current = false;
    followRef.current = true;
    setLoading(true);
    setError(null);
    setPlaying(false);
    setEvents([]);
    setCursor(0);

    fetchEventHistory(taskId)
      .then((res) => {
        if (cancelled) return;
        setSource(res.source);
        setEvents(res.events);
        setCursor(res.events.length);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setError(e instanceof Error ? e.message : String(e));
      })
      .finally(() => {
        if (cancelled) return;
        setLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [taskId]);

  // ---- 2. 兜底：历史 API 无数据时回落到 Task.events 快照 ----
  useEffect(() => {
    if (loading || error !== null) return;
    if (events.length > 0) return;
    if (fallbackUsedRef.current) return;
    if (!fallbackEvents || fallbackEvents.length === 0) return;
    fallbackUsedRef.current = true;
    setSource('snapshot');
    setEvents(fallbackEvents);
    setCursor(fallbackEvents.length);
  }, [loading, error, events.length, fallbackEvents]);

  // ---- 3. SSE 实时增量（仅运行中的任务）----
  useEffect(() => {
    if (!taskId || !liveEnabled) {
      setLive(false);
      return;
    }
    const close = subscribeTaskEvents(taskId, (e) => {
      const incoming: RingEvent = e;
      setEvents((prev) => mergeEvents(prev, [incoming]));
    });
    setLive(true);
    return () => {
      close();
      setLive(false);
    };
  }, [taskId, liveEnabled]);

  // ---- 4. 时间线变长时同步游标（跟随末尾 / 夹紧越界）----
  useEffect(() => {
    totalRef.current = events.length;
    setCursor((c) => (followRef.current ? events.length : Math.min(c, events.length)));
  }, [events.length]);

  // ---- 5. 自动播放 ----
  useEffect(() => {
    if (!playing) return;
    const total = events.length;
    if (total === 0) {
      setPlaying(false);
      return;
    }
    const interval = window.setInterval(() => {
      setCursor((c) => Math.min(c + 1, total));
    }, Math.round(BASE_STEP_MS / speed));
    return () => window.clearInterval(interval);
  }, [playing, speed, events.length]);

  // ---- 6. 播放到末尾自动停止 ----
  useEffect(() => {
    if (!playing) return;
    if (events.length > 0 && cursor >= events.length) {
      setPlaying(false);
      followRef.current = true;
    }
  }, [playing, cursor, events.length]);

  const play = useCallback(() => {
    followRef.current = false;
    setCursor((c) => (c >= totalRef.current ? 0 : c));
    setPlaying(true);
  }, []);

  const pause = useCallback(() => {
    setPlaying(false);
  }, []);

  const togglePlay = useCallback(() => {
    if (playing) {
      setPlaying(false);
      return;
    }
    play();
  }, [playing, play]);

  const seek = useCallback((next: number) => {
    const total = totalRef.current;
    const clamped = Math.max(0, Math.min(Math.round(next), total));
    followRef.current = clamped >= total;
    setPlaying(false);
    setCursor(clamped);
  }, []);

  const stepForward = useCallback(() => {
    setPlaying(false);
    setCursor((c) => {
      const next = Math.min(c + 1, totalRef.current);
      followRef.current = next >= totalRef.current;
      return next;
    });
  }, []);

  const stepBack = useCallback(() => {
    setPlaying(false);
    followRef.current = false;
    setCursor((c) => Math.max(0, c - 1));
  }, []);

  const restart = useCallback(() => {
    setPlaying(false);
    followRef.current = false;
    setCursor(0);
  }, []);

  const setSpeed = useCallback((next: ReplaySpeed) => {
    setSpeedState(next);
  }, []);

  const visibleEvents = useMemo(() => events.slice(0, cursor), [events, cursor]);
  const atEnd = cursor >= events.length;

  return useMemo<TaskEventTimeline>(
    () => ({
      events,
      visibleEvents,
      cursor,
      total: events.length,
      atEnd,
      playing,
      speed,
      live,
      loading,
      error,
      source,
      play,
      pause,
      togglePlay,
      stepForward,
      stepBack,
      seek,
      setSpeed,
      restart,
    }),
    [
      events,
      visibleEvents,
      cursor,
      atEnd,
      playing,
      speed,
      live,
      loading,
      error,
      source,
      play,
      pause,
      togglePlay,
      stepForward,
      stepBack,
      seek,
      setSpeed,
      restart,
    ],
  );
}

/**
 * 实时动画偏好（性能开关），持久化到 localStorage。
 *
 * 默认开启；读取失败（隐私模式 / 禁用存储）时回退为开启。
 *
 * @returns [是否开启动画, 设置函数]
 */
export function useAnimatePreference(): [boolean, (next: boolean) => void] {
  const [animate, setAnimate] = useState<boolean>(readAnimatePreference);

  const update = useCallback((next: boolean) => {
    setAnimate(next);
    try {
      window.localStorage.setItem(ANIMATE_STORAGE_KEY, next ? '1' : '0');
    } catch {
      // 存储不可用（隐私模式）时仅保留内存态。
    }
  }, []);

  return [animate, update];
}

/** 读取动画偏好：缺省为开启。 */
function readAnimatePreference(): boolean {
  try {
    const raw = window.localStorage.getItem(ANIMATE_STORAGE_KEY);
    return raw === null ? true : raw === '1';
  } catch {
    return true;
  }
}
