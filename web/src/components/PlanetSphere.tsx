/**
 * PlanetSphere —— 大屏监控核心可视化：3D 多任务「星球」。
 *
 * 视觉隐喻：
 *   - 球体     = RSI 优化平台本体（线框球 + 大气光晕 + 星空背景）
 *   - 每条纬线 = 一个运行中的优化任务
 *   - 线上的 10 个点 = 任务流经的 10 个流程环节（STAGES）
 *
 * 实现：**不引入 three.js / WebGL**，纯 Canvas 2D + 球面坐标数学投影：
 *   x = cosφ·cosθ, y = sinφ, z = cosφ·sinθ
 *   → 绕 Y 轴自转 + 绕 X 轴倾斜 → 透视投影 → 屏幕坐标
 * 每帧按 depth 排序绘制，实现前后遮挡（远处缩小并降低不透明度），形成体积感。
 *
 * 性能：
 *   - 单 rAF 主循环，暂停时降频到 ~15fps（保留脉冲动画），页面隐藏时跳过绘制；
 *   - 光晕用离屏径向渐变精灵（drawImage）代替 shadowBlur，避免逐帧重建渐变；
 *   - 节点总数 > 50 时自动降级（去掉光晕、减少采样点、省略线框）。
 */

import { useCallback, useEffect, useRef } from 'react';
import { Button, Tooltip } from 'antd';
import { PauseCircleOutlined, PlayCircleOutlined } from '@ant-design/icons';

/** 任务流经的 10 个流程环节（与后端 stage 完全对齐）。 */
export const STAGES = [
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
] as const;

export type StageName = (typeof STAGES)[number];

/** 环节中文名（气泡 / 进度条 / 事件流共用）。 */
export const STAGE_LABELS: Record<string, string> = {
  CREATED: '初始化',
  DISCOVERING: '程序探查',
  BASELINING: '基线测量',
  ANALYZING: '瓶颈分析',
  PLANNING: '策略规划',
  OPTIMIZING: '候选生成',
  EXPERIMENTING: '实验验证',
  EVALUATING: '结果评估',
  ITERATING: '迭代收敛',
  COMPLETED: '完成交付',
  // 非流程态（终态/暂停）的中文兜底，保证进度条不出现英文原值。
  FAILED: '执行失败',
  CANCELLED: '已取消',
  PAUSED: '已暂停',
  WAITING_APPROVAL: '等待审批',
  BUDGET_EXCEEDED: '预算超限',
  ENVIRONMENT_UNSTABLE: '环境不稳定',
};

/** 是否为合法环节名。 */
export function isStage(value: string): boolean {
  return (STAGES as readonly string[]).includes(value);
}

/** 环节中文名（未知值原样返回）。 */
export function stageLabelOf(stage: string): string {
  return STAGE_LABELS[stage] ?? stage;
}

/** 环节序号（未知值回退 0）。 */
export function stageIndexOf(stage: string): number {
  const idx = (STAGES as readonly string[]).indexOf(stage);
  return idx < 0 ? 0 : idx;
}

/** 渲染一个任务星球所需的最小数据模型（由页面从 API + SSE 状态推导）。 */
export interface PlanetTask {
  /** 任务 ID（点击星球节点时回调给页面做跳转）。 */
  taskId: string;
  /** 任务名（通常为程序名，过长会被截断）。 */
  title: string;
  /** 当前环节（STAGES 之一，或终态）。 */
  stage: string;
  /** 当前轮次，0 = 尚未进入迭代。 */
  round: number;
  /** 最新事件摘要（气泡第二、三行）。 */
  message: string;
  /** 0..1 进度。 */
  progress: number;
  /** 纬线主色（#rrggbb）。 */
  color: string;
  /** 最近一次事件时间戳（ms），用于挑选「最近活跃」的气泡。 */
  updatedAt: number;
  /** 任务是否已完成（完成后 10 个节点全绿）。 */
  finished: boolean;
}

interface Props {
  /** 运行中的任务（超过 MAX_RINGS 时只画前 N 条线，其余由页面列表补充）。 */
  tasks: PlanetTask[];
  /** 自转是否暂停。 */
  paused: boolean;
  /** 暂停/恢复自转。 */
  onTogglePause: () => void;
  /** 点击某个任务的节点/纬线 → 打开任务详情。 */
  onSelectTask?: (taskId: string) => void;
  /**
   * 悬停某个任务的节点 → 上报该任务 ID；离开上报 null。
   *
   * 与 three.js 版语义完全一致（大屏用它联动右侧事件流的 tab）。
   * 可选：不传就是纯展示。
   */
  onHoverTask?: (taskId: string | null) => void;
}

// ---------- 几何与视觉常量 ----------

const TAU = Math.PI * 2;
/** 最多渲染的纬线条数（超过后交给页面下方列表，避免球体拥挤）。 */
const MAX_RINGS = 5;
/** 自转一圈耗时（秒）—— 刻意放慢，长时间观看不晕。 */
const SPIN_SECONDS = 20;
/** 透视焦距（越小透视越强）。 */
const FOCAL = 2.9;
/** 绕 X 轴倾斜角（弧度），让纬线呈现椭圆轨道感。 */
const TILT = 0.42;
/** 纬线最大纬度（弧度），约 56°。 */
const MAX_LAT = (56 * Math.PI) / 180;
/** 高/低精度下每条纬线的采样点数。 */
const SEG_HI = 72;
const SEG_LO = 44;
/** 节点数超过该阈值 → 降级渲染。 */
const MAX_NODES_HI = 50;

const FONT_STACK =
  "-apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Microsoft YaHei', sans-serif";

const COLOR_DONE = '#22c55e';
const COLOR_PENDING = '#64748b';
const COLOR_WIRE = '#38bdf8';

// ---------- 类型 ----------

/** 投影结果：屏幕坐标 + 深度。depth ∈ [-1, 1]，1 = 最远，-1 = 最近。 */
interface Projected {
  x: number;
  y: number;
  depth: number;
  /** 透视缩放系数（0.74 远 ~ 1.53 近）。 */
  scale: number;
}

type Projector = (lat: number, lon: number) => Projected;

interface Star {
  /** 归一化坐标 0..1。 */
  x: number;
  y: number;
  r: number;
  /** 闪烁相位。 */
  phase: number;
}

/** 命中测试用：一帧内投影出的节点位置。 */
interface NodeHit {
  x: number;
  y: number;
  taskId: string;
  title: string;
  index: number;
  stage: string;
  /** 0（远）.. 1（近），用于过滤背面节点不可命中。 */
  front: number;
}

interface DrawEnv {
  ctx: CanvasRenderingContext2D;
  proj: Projector;
  w: number;
  h: number;
  cx: number;
  cy: number;
  R: number;
  clock: number;
  hoverTaskId: string | null;
  lowQuality: boolean;
}

// ---------- 纯函数工具 ----------

function clamp(value: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, value));
}

/**
 * 事件摘要压缩：压掉换行并截断。
 *
 * 球面上同时挂多个气泡时空间很紧，长 message 会把气泡撑满整块画布。
 */
function summarizeText(text: string, max: number): string {
  const clean = text.replace(/\s+/g, ' ').trim();
  return clean.length <= max ? clean : `${clean.slice(0, max)}…`;
}

function hexToRgba(hex: string, alpha: number): string {
  const raw = hex.replace('#', '');
  const full =
    raw.length === 3
      ? raw
          .split('')
          .map((c) => c + c)
          .join('')
      : raw;
  const num = Number.parseInt(full, 16);
  if (!Number.isFinite(num) || full.length !== 6) return `rgba(148, 163, 184, ${alpha})`;
  const r = (num >> 16) & 255;
  const g = (num >> 8) & 255;
  const b = num & 255;
  return `rgba(${r}, ${g}, ${b}, ${alpha})`;
}

/** 离屏光晕精灵缓存（同色只渲染一次，逐帧 drawImage 极快）。 */
const glowCache = new Map<string, HTMLCanvasElement>();

function glowSprite(color: string): HTMLCanvasElement | null {
  const cached = glowCache.get(color);
  if (cached) return cached;
  const canvas = document.createElement('canvas');
  canvas.width = 64;
  canvas.height = 64;
  const g = canvas.getContext('2d');
  if (!g) return null;
  const grad = g.createRadialGradient(32, 32, 0, 32, 32, 32);
  grad.addColorStop(0, hexToRgba(color, 0.95));
  grad.addColorStop(0.32, hexToRgba(color, 0.42));
  grad.addColorStop(1, hexToRgba(color, 0));
  g.fillStyle = grad;
  g.fillRect(0, 0, 64, 64);
  glowCache.set(color, canvas);
  return canvas;
}

/** 构造投影函数：球面 (lat, lon) → 屏幕坐标。 */
function makeProjector(cx: number, cy: number, R: number, angle: number, tilt: number): Projector {
  const ca = Math.cos(angle);
  const sa = Math.sin(angle);
  const ct = Math.cos(tilt);
  const st = Math.sin(tilt);
  return (lat: number, lon: number): Projected => {
    const cl = Math.cos(lat);
    const ux = cl * Math.cos(lon);
    const uy = Math.sin(lat);
    const uz = cl * Math.sin(lon);
    // 绕 Y 轴自转
    const x1 = ux * ca + uz * sa;
    const z1 = -ux * sa + uz * ca;
    // 绕 X 轴倾斜
    const y2 = uy * ct - z1 * st;
    const z2 = uy * st + z1 * ct;
    const persp = FOCAL / (FOCAL + z2); // z2=+1(远) → 0.74；z2=-1(近) → 1.53
    return {
      x: cx + x1 * R * persp,
      y: cy - y2 * R * persp,
      depth: z2,
      scale: persp,
    };
  };
}

/** 第 i 条纬线的纬度：任务数自适应地均匀铺开（1 个居中，多个对称分布）。 */
function ringLat(i: number, total: number): number {
  if (total <= 1) return 0;
  return -MAX_LAT + (2 * MAX_LAT * i) / (total - 1);
}

/** 第 i 条纬线的相位偏移：让不同任务的节点错开，避免视觉上竖排对齐。 */
function ringPhase(i: number): number {
  return i * 0.42;
}

/** 沿 (lat, lon(t)) 采样出一条折线。 */
function samplePath(
  proj: Projector,
  segments: number,
  at: (t: number) => [number, number],
): Projected[] {
  const pts: Projected[] = [];
  for (let k = 0; k <= segments; k++) {
    const [lat, lon] = at(k / segments);
    pts.push(proj(lat, lon));
  }
  return pts;
}

/**
 * 按深度把折线拆成「远/近」两段分别描边，实现前后遮挡观感。
 * 一条闭合纬线在半球交界处只有两处跨越，因此每侧通常是 1 段连续路径。
 */
function strokeDepthSide(
  ctx: CanvasRenderingContext2D,
  pts: Projected[],
  color: string,
  front: boolean,
  lineWidth: number,
  alpha: number,
): void {
  if (alpha <= 0.004) return;
  ctx.beginPath();
  let started = false;
  for (let i = 1; i < pts.length; i++) {
    const prev = pts[i - 1];
    const cur = pts[i];
    const isFront = (prev.depth + cur.depth) / 2 <= 0;
    if (isFront === front) {
      if (!started) {
        ctx.moveTo(prev.x, prev.y);
        started = true;
      }
      ctx.lineTo(cur.x, cur.y);
    } else {
      started = false;
    }
  }
  ctx.strokeStyle = color;
  ctx.lineWidth = lineWidth;
  ctx.globalAlpha = alpha;
  ctx.stroke();
  ctx.globalAlpha = 1;
}

function roundRectPath(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  r: number,
): void {
  const radius = Math.min(r, w / 2, h / 2);
  ctx.beginPath();
  ctx.moveTo(x + radius, y);
  ctx.lineTo(x + w - radius, y);
  ctx.arcTo(x + w, y, x + w, y + radius, radius);
  ctx.lineTo(x + w, y + h - radius);
  ctx.arcTo(x + w, y + h, x + w - radius, y + h, radius);
  ctx.lineTo(x + radius, y + h);
  ctx.arcTo(x, y + h, x, y + h - radius, radius);
  ctx.lineTo(x, y + radius);
  ctx.arcTo(x, y, x + radius, y, radius);
  ctx.closePath();
}

function ellipsize(ctx: CanvasRenderingContext2D, text: string, maxWidth: number): string {
  if (ctx.measureText(text).width <= maxWidth) return text;
  let cut = text;
  while (cut.length > 1 && ctx.measureText(`${cut}…`).width > maxWidth) {
    cut = cut.slice(0, -1);
  }
  return `${cut}…`;
}

// ---------- 分段绘制 ----------

/** 星空背景：少量粒子 + 慢速闪烁。 */
function drawStars(
  ctx: CanvasRenderingContext2D,
  stars: Star[],
  clock: number,
  w: number,
  h: number,
): void {
  for (const s of stars) {
    const twinkle = 0.3 + 0.7 * Math.abs(Math.sin(clock * 0.55 + s.phase));
    ctx.globalAlpha = twinkle * 0.5;
    ctx.fillStyle = '#9ec5ff';
    ctx.beginPath();
    ctx.arc(s.x * w, s.y * h, s.r, 0, TAU);
    ctx.fill();
  }
  ctx.globalAlpha = 1;
}

/** 线框球：4 条经线，按前后两半分别描边（远侧被球体填充压暗）。 */
function drawWireframe(env: DrawEnv, front: boolean): void {
  const { ctx, proj, R, lowQuality } = env;
  if (lowQuality) return;
  const segments = 40;
  for (let m = 0; m < 4; m++) {
    const lon = (m * Math.PI) / 4;
    const pts = samplePath(proj, segments, (t) => [-Math.PI / 2 + Math.PI * t, lon]);
    strokeDepthSide(ctx, pts, COLOR_WIRE, front, 1, front ? 0.09 : 0.05);
  }
  // 赤道参考线（更亮一点，作为"平台赤道"）
  const equator = samplePath(proj, 64, (t) => [0, TAU * t]);
  strokeDepthSide(ctx, equator, COLOR_WIRE, front, 1.1, front ? 0.13 : 0.06);
  // 大气边缘光
  if (front) {
    ctx.beginPath();
    ctx.arc(env.cx, env.cy, R * 1.01, 0, TAU);
    ctx.strokeStyle = hexToRgba(COLOR_WIRE, 0.2);
    ctx.lineWidth = 1.2;
    ctx.stroke();
    ctx.beginPath();
    ctx.arc(env.cx, env.cy, R * 1.06, 0, TAU);
    ctx.strokeStyle = hexToRgba(COLOR_WIRE, 0.07);
    ctx.lineWidth = 6;
    ctx.stroke();
  }
}

/** 球体本体：中心偏亮的深蓝径向渐变，压暗"背面"元素形成体积感。 */
function drawSphereBody(ctx: CanvasRenderingContext2D, cx: number, cy: number, R: number): void {
  const grad = ctx.createRadialGradient(
    cx - R * 0.28,
    cy - R * 0.32,
    R * 0.08,
    cx,
    cy,
    R * 1.04,
  );
  grad.addColorStop(0, 'rgba(38, 74, 122, 0.42)');
  grad.addColorStop(0.55, 'rgba(13, 23, 41, 0.5)');
  grad.addColorStop(1, 'rgba(6, 11, 21, 0.12)');
  ctx.beginPath();
  ctx.arc(cx, cy, R * 1.02, 0, TAU);
  ctx.fillStyle = grad;
  ctx.fill();
}

/** 任务纬线：每条线 = 一个任务，悬停/聚焦时提亮。 */
function drawRings(
  env: DrawEnv,
  rings: PlanetTask[],
  front: boolean,
  focusTaskId: string | null,
): void {
  const { ctx, proj, lowQuality } = env;
  const segments = lowQuality ? SEG_LO : SEG_HI;
  rings.forEach((task, i) => {
    const lat = ringLat(i, rings.length);
    const phase = ringPhase(i);
    const pts = samplePath(proj, segments, (t) => [lat, phase + TAU * t]);
    const isFocus = task.taskId === focusTaskId || task.taskId === env.hoverTaskId;
    const baseAlpha = front ? (isFocus ? 0.95 : 0.62) : isFocus ? 0.3 : 0.16;
    strokeDepthSide(ctx, pts, task.color, front, front ? 1.9 : 1.1, baseAlpha);
  });
}

/** 节点 + 命中框 + 纬线任务标签。 */
function drawNodes(
  env: DrawEnv,
  rings: PlanetTask[],
  hits: NodeHit[],
): void {
  const { ctx, proj, clock, lowQuality } = env;

  interface Entry {
    p: Projected;
    task: PlanetTask;
    index: number;
    state: 'done' | 'active' | 'pending';
  }
  const entries: Entry[] = [];
  const labelPts: { p: Projected; task: PlanetTask }[] = [];

  rings.forEach((task, i) => {
    const lat = ringLat(i, rings.length);
    const phase = ringPhase(i);
    const activeIdx = task.finished ? -1 : clamp(stageIndexOf(task.stage), 0, STAGES.length - 1);
    let frontMost: Projected | null = null;
    for (let k = 0; k < STAGES.length; k++) {
      const p = proj(lat, phase + (TAU * k) / STAGES.length);
      const state: Entry['state'] = task.finished || k < activeIdx ? 'done' : k === activeIdx ? 'active' : 'pending';
      entries.push({ p, task, index: k, state });
      if (!frontMost || p.depth < frontMost.depth) frontMost = p;
      const front = (1 - p.depth) / 2;
      if (front > 0.34) {
        hits.push({
          x: p.x,
          y: p.y,
          taskId: task.taskId,
          title: task.title,
          index: k,
          stage: STAGES[k],
          front,
        });
      }
    }
    if (frontMost) labelPts.push({ p: frontMost, task });
  });

  // 远 → 近排序，实现遮挡
  entries.sort((a, b) => b.p.depth - a.p.depth);

  for (const entry of entries) {
    const { p, task, state } = entry;
    const front = (1 - p.depth) / 2;
    const alpha = 0.16 + 0.84 * front;
    const s = p.scale;
    const isFocus = task.taskId === env.hoverTaskId;

    if (state === 'active') {
      // 呼吸脉冲
      const pulse = 0.5 + 0.5 * Math.sin(clock * 2.6);
      if (!lowQuality) {
        const sprite = glowSprite(task.color);
        if (sprite) {
          const gr = 26 * s * (0.85 + 0.3 * pulse);
          ctx.globalAlpha = 0.55 * alpha;
          ctx.drawImage(sprite, p.x - gr, p.y - gr, gr * 2, gr * 2);
          ctx.globalAlpha = 1;
        }
      }
      // 扩散光圈
      ctx.beginPath();
      ctx.arc(p.x, p.y, (6 + pulse * 11) * s, 0, TAU);
      ctx.strokeStyle = hexToRgba(task.color, 0.55 * (1 - pulse) * alpha);
      ctx.lineWidth = 1.6;
      ctx.stroke();
      // 实心高亮核
      const core = (5 + pulse * 0.9) * s * (isFocus ? 1.18 : 1);
      ctx.beginPath();
      ctx.arc(p.x, p.y, core, 0, TAU);
      ctx.fillStyle = hexToRgba(task.color, alpha);
      ctx.fill();
      ctx.beginPath();
      ctx.arc(p.x, p.y, core * 0.45, 0, TAU);
      ctx.fillStyle = `rgba(255, 255, 255, ${0.85 * alpha})`;
      ctx.fill();
      continue;
    }

    const radius = (state === 'done' ? 3.5 : 2.4) * s * (0.85 + 0.25 * front);
    if (state === 'done' && !lowQuality) {
      const sprite = glowSprite(COLOR_DONE);
      if (sprite) {
        const gr = radius * 5;
        ctx.globalAlpha = 0.3 * alpha;
        ctx.drawImage(sprite, p.x - gr, p.y - gr, gr * 2, gr * 2);
        ctx.globalAlpha = 1;
      }
    }
    ctx.beginPath();
    ctx.arc(p.x, p.y, radius, 0, TAU);
    ctx.fillStyle = state === 'done' ? hexToRgba(COLOR_DONE, alpha) : hexToRgba(COLOR_PENDING, 0.55 * alpha);
    ctx.fill();
  }

  // 纬线所属任务名（贴在每条线最近点外侧）
  ctx.textAlign = 'center';
  ctx.textBaseline = 'middle';
  ctx.font = `11px ${FONT_STACK}`;
  ctx.lineJoin = 'round';
  for (const { p, task } of labelPts) {
    const dx = p.x - env.cx;
    const dy = p.y - env.cy;
    const len = Math.hypot(dx, dy) || 1;
    const tx = p.x + (dx / len) * 15;
    const ty = p.y + (dy / len) * 15;
    const front = (1 - p.depth) / 2;
    const text = ellipsize(ctx, task.title, 92);
    const x = clamp(tx, 40, env.w - 40);
    const y = clamp(ty, 14, env.h - 12);
    // 深色描边保证文字压在线条/节点上依然可读
    ctx.strokeStyle = 'rgba(6, 11, 21, 0.78)';
    ctx.lineWidth = 3;
    ctx.strokeText(text, x, y);
    ctx.fillStyle = hexToRgba(task.color, 0.35 + 0.6 * front);
    ctx.fillText(text, x, y);
  }
  ctx.textAlign = 'left';
  ctx.textBaseline = 'alphabetic';
}

/** 气泡：跟随当前执行节点，带引线 + 圆角背景。 */
function drawBubble(
  env: DrawEnv,
  anchor: { x: number; y: number },
  lines: { text: string; color: string; font: string; maxWidth: number }[],
  accent: string,
  opacity = 1,
): void {
  const { ctx, w, h } = env;
  const prevAlpha = ctx.globalAlpha;
  ctx.globalAlpha = clamp(opacity, 0, 1);
  ctx.font = lines[0]?.font ?? `12px ${FONT_STACK}`;
  const widths = lines.map((line) => {
    ctx.font = line.font;
    return Math.min(ctx.measureText(line.text).width, line.maxWidth);
  });
  const padX = 10;
  const padY = 7;
  const lineHeight = 15;
  const bw = Math.max(...widths, 60) + padX * 2;
  const bh = lines.length * lineHeight + padY * 2 - 4;
  const bx = clamp(anchor.x - bw / 2, 10, Math.max(10, w - bw - 10));
  let by = anchor.y - 18 - bh;
  if (by < 8) by = anchor.y + 20;
  by = clamp(by, 8, Math.max(8, h - bh - 8));

  // 引线
  ctx.beginPath();
  ctx.moveTo(clamp(anchor.x, bx + 12, bx + bw - 12), anchor.y);
  ctx.lineTo(clamp(anchor.x, bx + 12, bx + bw - 12), by + bh);
  ctx.strokeStyle = hexToRgba(accent, 0.45);
  ctx.lineWidth = 1;
  ctx.stroke();

  // 卡片
  roundRectPath(ctx, bx, by, bw, bh, 9);
  ctx.fillStyle = 'rgba(9, 15, 26, 0.94)';
  ctx.fill();
  ctx.strokeStyle = hexToRgba(accent, 0.55);
  ctx.lineWidth = 1;
  ctx.stroke();

  // 文本
  ctx.textAlign = 'left';
  ctx.textBaseline = 'top';
  let cursorY = by + padY;
  lines.forEach((line) => {
    ctx.font = line.font;
    ctx.fillStyle = line.color;
    ctx.fillText(ellipsize(ctx, line.text, line.maxWidth), bx + padX, cursorY);
    cursorY += lineHeight;
  });
  ctx.textBaseline = 'alphabetic';
  ctx.globalAlpha = prevAlpha;
}

/** 待命态：无运行中任务时的静默星球。 */
function drawIdle(env: DrawEnv): void {
  const { ctx, proj, cx, cy, R, clock, w, h } = env;
  // 一圈缓慢流动的待命轨道
  const pts = samplePath(proj, 72, (t) => [0.36, TAU * t]);
  ctx.setLineDash([5, 9]);
  ctx.beginPath();
  pts.forEach((p, i) => (i === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
  ctx.strokeStyle = hexToRgba(COLOR_WIRE, 0.22);
  ctx.lineWidth = 1;
  ctx.stroke();
  ctx.setLineDash([]);

  // 中心核心（微弱脉动）
  const pulse = 0.5 + 0.5 * Math.sin(clock * 1.8);
  const sprite = glowSprite(COLOR_WIRE);
  if (sprite) {
    const gr = R * 0.5 * (0.9 + 0.15 * pulse);
    ctx.globalAlpha = 0.5;
    ctx.drawImage(sprite, cx - gr, cy - gr, gr * 2, gr * 2);
    ctx.globalAlpha = 1;
  }

  ctx.textAlign = 'center';
  ctx.textBaseline = 'middle';
  ctx.font = `600 13px ${FONT_STACK}`;
  ctx.fillStyle = 'rgba(147, 163, 189, 0.9)';
  ctx.fillText('STANDBY', cx, cy - 8);
  ctx.font = `12px ${FONT_STACK}`;
  ctx.fillStyle = 'rgba(100, 116, 139, 0.9)';
  ctx.fillText('暂无运行中任务 · 平台待命', cx, cy + 12);
  ctx.textAlign = 'left';
  ctx.textBaseline = 'alphabetic';

  // 边界提示（避免完全空白）
  if (w > 320 && h > 240) {
    ctx.font = `11px ${FONT_STACK}`;
    ctx.fillStyle = 'rgba(100, 116, 139, 0.55)';
    ctx.textAlign = 'center';
    ctx.fillText('创建优化任务后，每条纬线将承载一个实时任务', cx, h - 26);
    ctx.textAlign = 'left';
  }
}

// ---------- 组件 ----------

/**
 * 大屏星球组件。
 *
 * 自转/暂停由页面控制（`paused` + `onTogglePause`），内部 rAF 循环独立于 React 渲染，
 * 因此每帧不会触发任何 setState。
 */
export default function PlanetSphere({
  tasks,
  paused,
  onTogglePause,
  onSelectTask,
  onHoverTask,
}: Props) {
  const wrapRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const sizeRef = useRef<{ w: number; h: number }>({ w: 0, h: 0 });
  const angleRef = useRef(0);
  const clockRef = useRef(0);
  const pausedRef = useRef(paused);
  const tasksRef = useRef<PlanetTask[]>(tasks);
  const hoverRef = useRef<NodeHit | null>(null);
  const hitsRef = useRef<NodeHit[]>([]);
  const starsRef = useRef<Star[]>([]);
  /** 上一次上报的悬停任务 ID：只在变化时回调，避免 mousemove 高频触发上层 setState。 */
  const hoverNotifiedRef = useRef<string | null>(null);

  const notifyHover = useCallback(
    (hit: NodeHit | null): void => {
      const taskId = hit?.taskId ?? null;
      if (hoverNotifiedRef.current === taskId) return;
      hoverNotifiedRef.current = taskId;
      onHoverTask?.(taskId);
    },
    [onHoverTask],
  );

  // 同步 props → refs（供 rAF 循环读取，避免重启循环）
  useEffect(() => {
    pausedRef.current = paused;
  }, [paused]);

  useEffect(() => {
    tasksRef.current = tasks;
  }, [tasks]);

  /** 依据尺寸重建星空（归一化坐标，随窗口自适应）。 */
  const rebuildStars = useCallback((w: number, h: number) => {
    const count = clamp(Math.round((w * h) / 15000), 24, 90);
    const stars: Star[] = [];
    for (let i = 0; i < count; i++) {
      // 确定性伪随机（黄金分割），避免每次 resize 星位乱跳
      const seedX = (i * 0.6180339887) % 1;
      const seedY = (i * 0.4142135624 + 0.17) % 1;
      stars.push({
        x: seedX,
        y: seedY,
        r: 0.5 + ((i * 7) % 5) * 0.28,
        phase: ((i * 1.7) % 6.28) as number,
      });
    }
    starsRef.current = stars;
  }, []);

  const draw = useCallback(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const { w, h } = sizeRef.current;
    if (w < 80 || h < 80) return;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;

    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const pxW = Math.round(w * dpr);
    const pxH = Math.round(h * dpr);
    if (canvas.width !== pxW || canvas.height !== pxH) {
      canvas.width = pxW;
      canvas.height = pxH;
    }
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, w, h);

    const rings = tasksRef.current.slice(0, MAX_RINGS);
    const nodeTotal = rings.length * STAGES.length;
    const env: DrawEnv = {
      ctx,
      proj: makeProjector(w / 2, h / 2, Math.min(w, h) * 0.32, angleRef.current, TILT),
      w,
      h,
      cx: w / 2,
      cy: h / 2,
      R: Math.min(w, h) * 0.32,
      clock: clockRef.current,
      hoverTaskId: hoverRef.current?.taskId ?? null,
      lowQuality: nodeTotal > MAX_NODES_HI,
    };

    // 「最近有事件更新」的任务：用于纬线高亮（气泡已改为每任务一个）
    let focused: PlanetTask | null = null;
    for (const task of rings) {
      if (!focused || task.updatedAt > focused.updatedAt) focused = task;
    }

    drawStars(ctx, starsRef.current, env.clock, w, h);
    drawWireframe(env, false);
    drawRings(env, rings, false, focused?.taskId ?? null);
    drawSphereBody(ctx, env.cx, env.cy, env.R);
    drawWireframe(env, true);
    drawRings(env, rings, true, focused?.taskId ?? null);

    const hits: NodeHit[] = [];
    if (rings.length === 0) {
      drawIdle(env);
      hitsRef.current = [];
    } else {
      drawNodes(env, rings, hits);
      hitsRef.current = hits;

      // 每任务一个气泡（与 three.js 版对齐）。
      //
      // 旧实现只给「updatedAt 最新的那一个任务」画气泡，其余任务的活跃节点只有
      // 脉冲光环没有文字 —— 结果就是「球上同时跑 3 个任务，却只看到 1 个状态」。
      const placements = rings.map((task, ringIndex) => {
        const index = task.finished
          ? STAGES.length - 1
          : clamp(stageIndexOf(task.stage), 0, STAGES.length - 1);
        const p = env.proj(
          ringLat(ringIndex, rings.length),
          ringPhase(ringIndex) + (TAU * index) / STAGES.length,
        );
        return { task, x: p.x, y: p.y, back: p.depth > 0 };
      });

      // 防重叠：x 相近的气泡按 y 升序往下推开（2D 版气泡高约 50px、宽约 200px）
      const stack = [...placements].sort((a, b) => a.y - b.y);
      for (let i = 1; i < stack.length; i++) {
        const prev = stack[i - 1];
        const cur = stack[i];
        if (Math.abs(cur.x - prev.x) < 210 && cur.y - prev.y < 58) cur.y = prev.y + 58;
      }
      // 背面先画、正面后画，避免背面的卡片压住正面的卡片
      stack.sort((a, b) => Number(b.back) - Number(a.back));

      for (const placement of stack) {
        const task = placement.task;
        const hot = env.hoverTaskId === task.taskId;
        const dim = env.hoverTaskId !== null && !hot;
        const alpha = placement.back ? (hot ? 0.8 : 0.45) : dim ? 0.66 : 1;
        const roundPrefix = task.round > 0 ? `第 ${task.round} 轮 · ` : '';
        drawBubble(
          env,
          { x: placement.x, y: placement.y },
          [
            {
              text: `${task.title} · ${roundPrefix}${stageLabelOf(task.finished ? 'COMPLETED' : task.stage)}`,
              color: task.color,
              font: `600 11px ${FONT_STACK}`,
              maxWidth: 196,
            },
            {
              text: summarizeText(task.message || '等待 Agent 事件…', 24),
              color: 'rgba(147, 163, 189, 0.95)',
              font: `10px ${FONT_STACK}`,
              maxWidth: 196,
            },
          ],
          task.color,
          alpha,
        );
      }

      // 悬停气泡：补充「第几个环节 / 三态」明细（在每任务气泡之上再叠一层）
      const hover = hoverRef.current;
      if (hover) {
        const hoveredTask = rings.find((t) => t.taskId === hover.taskId);
        const activeIdx = hoveredTask ? clamp(stageIndexOf(hoveredTask.stage), 0, STAGES.length - 1) : 0;
        const stateText = hoveredTask?.finished || hover.index < activeIdx
          ? '已完成'
          : hover.index === activeIdx
            ? '执行中'
            : '待执行';
        drawBubble(
          env,
          { x: hover.x, y: hover.y },
          [
            {
              text: hover.title,
              color: 'rgba(203, 213, 225, 0.95)',
              font: `11px ${FONT_STACK}`,
              maxWidth: 180,
            },
            {
              text: `${hover.index + 1}/10 ${stageLabelOf(hover.stage)} · ${stateText}`,
              color: '#e2e8f0',
              font: `600 11px ${FONT_STACK}`,
              maxWidth: 180,
            },
          ],
          '#94a3b8',
        );
      }
    }

    ctx.globalAlpha = 1;
  }, []);

  // 尺寸监听
  useEffect(() => {
    const wrap = wrapRef.current;
    if (!wrap) return;
    const apply = () => {
      const rect = wrap.getBoundingClientRect();
      const nextW = Math.max(0, Math.floor(rect.width));
      const nextH = Math.max(0, Math.floor(rect.height));
      const changed = nextW !== sizeRef.current.w || nextH !== sizeRef.current.h;
      sizeRef.current = { w: nextW, h: nextH };
      if (changed) rebuildStars(nextW, nextH);
    };
    apply();
    const observer = new ResizeObserver(apply);
    observer.observe(wrap);
    return () => observer.disconnect();
  }, [rebuildStars]);

  // 主渲染循环：rAF + 暂停降频 + 页面隐藏跳过
  useEffect(() => {
    let raf = 0;
    let last = 0;
    const loop = (now: number) => {
      raf = window.requestAnimationFrame(loop);
      if (document.hidden) return;
      const minDelta = pausedRef.current ? 66 : 15;
      if (last !== 0 && now - last < minDelta) return;
      const dt = last === 0 ? 0.016 : Math.min(0.12, (now - last) / 1000);
      last = now;
      if (!pausedRef.current) {
        angleRef.current = (angleRef.current + (TAU / SPIN_SECONDS) * dt) % TAU;
      }
      clockRef.current += dt;
      draw();
    };
    raf = window.requestAnimationFrame(loop);
    return () => window.cancelAnimationFrame(raf);
  }, [draw]);

  const pickNode = useCallback((clientX: number, clientY: number): NodeHit | null => {
    const canvas = canvasRef.current;
    if (!canvas) return null;
    const rect = canvas.getBoundingClientRect();
    const x = clientX - rect.left;
    const y = clientY - rect.top;
    let best: NodeHit | null = null;
    let bestDist = 18;
    for (const hit of hitsRef.current) {
      const dist = Math.hypot(hit.x - x, hit.y - y);
      if (dist < bestDist) {
        best = hit;
        bestDist = dist;
      }
    }
    return best;
  }, []);

  const hiddenCount = Math.max(0, tasks.length - MAX_RINGS);

  return (
    <div
      ref={wrapRef}
      style={{
        position: 'relative',
        width: '100%',
        height: '100%',
        minHeight: 300,
        overflow: 'hidden',
      }}
    >
      <canvas
        ref={canvasRef}
        style={{ display: 'block', width: '100%', height: '100%', cursor: hoverRef.current ? 'pointer' : 'default' }}
        onMouseMove={(event) => {
          hoverRef.current = pickNode(event.clientX, event.clientY);
          const canvas = canvasRef.current;
          if (canvas) canvas.style.cursor = hoverRef.current ? 'pointer' : 'default';
          notifyHover(hoverRef.current);
        }}
        onMouseLeave={() => {
          hoverRef.current = null;
          const canvas = canvasRef.current;
          if (canvas) canvas.style.cursor = 'default';
          notifyHover(null);
        }}
        onClick={(event) => {
          const hit = pickNode(event.clientX, event.clientY);
          if (hit) onSelectTask?.(hit.taskId);
        }}
      />

      {/* 右上角：暂停/恢复自转 */}
      <div style={{ position: 'absolute', top: 6, right: 6, display: 'flex', gap: 6 }}>
        <Tooltip title={paused ? '恢复自转' : '暂停自转'} placement="left">
          <Button
            size="small"
            type="text"
            aria-label={paused ? '恢复自转' : '暂停自转'}
            icon={paused ? <PlayCircleOutlined /> : <PauseCircleOutlined />}
            onClick={onTogglePause}
            style={{ color: paused ? '#f59e0b' : '#93a3bd' }}
          />
        </Tooltip>
      </div>

      {/* 左下角：节点三态图例 */}
      <div
        style={{
          position: 'absolute',
          left: 10,
          bottom: 8,
          display: 'flex',
          gap: 12,
          fontSize: 11,
          color: '#93a3bd',
          pointerEvents: 'none',
        }}
      >
        <LegendItem color={COLOR_DONE} label="已完成" />
        <LegendItem color="#38bdf8" label="执行中" ring />
        <LegendItem color={COLOR_PENDING} label="待执行" />
      </div>

      {hiddenCount > 0 && (
        <div
          style={{
            position: 'absolute',
            right: 10,
            bottom: 8,
            fontSize: 11,
            color: '#93a3bd',
            pointerEvents: 'none',
          }}
        >
          球体仅承载最近 {MAX_RINGS} 个任务 · 另有 {hiddenCount} 个见下方进度列表
        </div>
      )}
    </div>
  );
}

/** 图例圆点。 */
function LegendItem({ color, label, ring = false }: { color: string; label: string; ring?: boolean }) {
  return (
    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
      <span
        style={{
          width: 8,
          height: 8,
          borderRadius: '50%',
          background: ring ? 'transparent' : color,
          border: ring ? `1.5px solid ${color}` : 'none',
          boxShadow: ring ? `0 0 6px ${color}` : `0 0 5px ${color}`,
        }}
      />
      {label}
    </span>
  );
}
