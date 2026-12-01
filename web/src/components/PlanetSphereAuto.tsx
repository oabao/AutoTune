/**
 * PlanetSphereAuto —— 星球渲染器的「运行时选择」包装层。
 *
 * 选择规则（优先级从高到低）：
 *   1. `localStorage['rsi.viz.renderer'] === 'canvas'` → 强制 Canvas 2D（用户手动降级）；
 *   2. `localStorage['rsi.viz.renderer'] === 'gl'`    → 只要 WebGL 可用就用 three.js；
 *   3. 未设置（`auto`）                              → WebGL 可用则用 three.js，否则 Canvas 2D；
 *   4. GL 版运行期抛错（context lost / 着色器编译失败）→ 自动回落 Canvas 2D（本次会话内不再重试）。
 *
 * 关键约束：
 *   - **three.js 必须懒加载**：`PlanetSphereGL` 走 `React.lazy`，只有真正需要 WebGL
 *     时才会触发动态 import，因此 three 不会进入首屏 `index-*.js`；
 *   - 加载期间与降级路径都用 `PlanetSphere`（Canvas 2D 版）兜底，**永不白屏**；
 *   - 对外 Props 与 `PlanetSphere` 逐字段一致，调用方可以无感替换。
 */

import {
  Component,
  Suspense,
  lazy,
  useMemo,
  useState,
  type ErrorInfo,
  type ReactNode,
} from 'react';
import PlanetSphere, { type PlanetTask } from './PlanetSphere';

/** 与 PlanetSphere（Canvas 2D 版）保持逐字段一致。 */
interface Props {
  /** 运行中的任务。 */
  tasks: PlanetTask[];
  /** 自转是否暂停。 */
  paused: boolean;
  /** 暂停/恢复自转。 */
  onTogglePause: () => void;
  /** 点击某个任务的节点 → 打开任务详情。 */
  onSelectTask?: (taskId: string) => void;
  /** 悬停某个任务的节点 → 上报任务 ID（离开上报 null）。两种渲染器都支持。 */
  onHoverTask?: (taskId: string | null) => void;
}

/** 渲染器偏好存储键（可在浏览器控制台手动修改，刷新后生效）。 */
export const RENDERER_STORAGE_KEY = 'rsi.viz.renderer';

/** `auto` = 自动（默认）；`gl` = 强制 three.js；`canvas` = 强制 Canvas 2D。 */
export type RendererMode = 'auto' | 'gl' | 'canvas';

/** 判断任意值是否为合法渲染器模式。 */
export function isRendererMode(value: unknown): value is RendererMode {
  return value === 'auto' || value === 'gl' || value === 'canvas';
}

/** 读取用户偏好（非法值/无 localStorage 环境 → `auto`）。 */
export function readRendererMode(): RendererMode {
  if (typeof window === 'undefined') return 'auto';
  try {
    const raw = window.localStorage.getItem(RENDERER_STORAGE_KEY);
    return isRendererMode(raw) ? raw : 'auto';
  } catch {
    return 'auto';
  }
}

/** 写入用户偏好（隐私模式 / 禁用 storage 时静默失败）。 */
export function writeRendererMode(mode: RendererMode): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(RENDERER_STORAGE_KEY, mode);
  } catch {
    // 忽略：写入失败时退化为「仅本次会话生效」
  }
}

/** WebGL 可用性缓存：同一会话只探测一次（避免反复创建临时上下文）。 */
let webglCache: boolean | null = null;

/**
 * 探测 WebGL 可用性。
 *
 * 做法：创建一个离屏 canvas 拿 `webgl2` / `webgl` 上下文，拿到后立刻用
 * `WEBGL_lose_context` 归还 —— 浏览器同时活跃的 WebGL 上下文数量有限（通常 16），
 * 若把探测用的上下文长期留着，多挂载几次就可能把配额吃光。
 */
export function detectWebGL(): boolean {
  if (typeof window === 'undefined' || typeof document === 'undefined') return false;
  try {
    const canvas = document.createElement('canvas');
    const attributes: WebGLContextAttributes = {
      alpha: false,
      antialias: false,
      depth: false,
      stencil: false,
      failIfMajorPerformanceCaveat: false,
    };
    const gl = (canvas.getContext('webgl2', attributes) ??
      canvas.getContext('webgl', attributes)) as WebGLRenderingContext | WebGL2RenderingContext | null;
    if (!gl) return false;
    // 主动释放上下文，避免占用配额
    const loseContext = gl.getExtension('WEBGL_lose_context');
    loseContext?.loseContext();
    return true;
  } catch {
    return false;
  }
}

/** 带缓存的 WebGL 可用性（供页面侧做展示判断）。 */
export function isWebGLAvailable(): boolean {
  if (webglCache === null) webglCache = detectWebGL();
  return webglCache;
}

/** three.js 版星球（动态 import → 独立 chunk，不进首屏）。 */
const PlanetSphereGL = lazy(() => import('./PlanetSphereGL'));

interface BoundaryProps {
  /** 出错时展示的内容（用 Canvas 2D 版兜底）。 */
  fallback: ReactNode;
  /** 出错回调（让外层记住「本次会话已失败」，不再重试 GL）。 */
  onError: (error: unknown) => void;
  children: ReactNode;
}

interface BoundaryState {
  failed: boolean;
}

/**
 * GL 版的错误边界。
 *
 * 为什么需要它：WebGL 的常见故障（context lost、显卡驱动重置、着色器编译失败）
 * 都发生在 rAF / 事件回调里，属于「运行期异步抛错」，try/catch 很难覆盖全部路径。
 * `PlanetSphereGL` 内部检测到致命错误后会在渲染期 `throw`，由这个边界兜住并
 * 换成 Canvas 2D 版 —— 用户看到的只是画风变化，而不是整页白屏。
 */
class GLBoundary extends Component<BoundaryProps, BoundaryState> {
  state: BoundaryState = { failed: false };

  static getDerivedStateFromError(): BoundaryState {
    return { failed: true };
  }

  componentDidCatch(error: unknown, info: ErrorInfo): void {
    // eslint-disable-next-line no-console
    console.warn('[PlanetSphereAuto] three.js 星球渲染失败，已回落 Canvas 2D：', error, info);
    this.props.onError(error);
  }

  render(): ReactNode {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}

/**
 * 星球入口组件：自动选择 three.js / Canvas 2D。
 *
 * 注意：`localStorage` 只在挂载时读取一次 —— 切换渲染器时调用方需要用
 * `key={mode}` 强制重新挂载（`EvolutionStarMap` 的头部切换器就是这么做的），
 * 这样才能真正卸载旧 WebGL 上下文并释放资源。
 */
export default function PlanetSphereAuto(props: Props) {
  // 挂载时读一次偏好（切换由调用方的 key 触发重新挂载）
  const [mode] = useState<RendererMode>(() => readRendererMode());
  // GL 本次会话失败过 → 恒定降级
  const [glFailed, setGlFailed] = useState<boolean>(false);
  // WebGL 可用性（模块级缓存，只探测一次）
  const webglReady = useMemo<boolean>(() => isWebGLAvailable(), []);

  const canvasFallback = <PlanetSphere {...props} />;

  if (mode === 'canvas' || glFailed || !webglReady) {
    return canvasFallback;
  }

  return (
    <GLBoundary fallback={canvasFallback} onError={() => setGlFailed(true)}>
      <Suspense fallback={canvasFallback}>
        <PlanetSphereGL {...props} />
      </Suspense>
    </GLBoundary>
  );
}
