/**
 * PlanetSphereGL —— 大屏星球「3D 版」：three.js / WebGL 实现。
 *
 * 与 `PlanetSphere.tsx`（Canvas 2D 版）**接口完全一致**，由 `PlanetSphereAuto.tsx`
 * 在运行时按「WebGL 可用性 + 用户偏好」二选一。本文件只在被 `React.lazy` 加载时
 * 才会进入产物，因此 three.js 不会打进首屏 index chunk。
 *
 * ---------------------------------------------------------------------------
 * 视觉返工记录（v2）
 * ---------------------------------------------------------------------------
 * v1 上线后实测观感不如 Canvas 2D 版，问题与修法：
 *
 *   1) **球体变成「空心光圈」**（最严重）
 *      根因：UnrealBloomPass 用 (0.92, 0.62, 0.24) —— threshold 0.24 让球体边缘的
 *      菲涅尔光壳整圈过曝发白，Bloom 把它糊成一个发光圆环；加上内核材质是
 *      深色 + 半透明（opacity 0.94），中间看起来是「透」的。
 *      修法：Bloom 收紧到 (0.38, 0.55, 0.72)，只让「执行中」节点这类高亮物体发光；
 *      球体改为**完全不透明**，并用 `applyLimbShading()` 往 MeshPhongMaterial 里注入
 *      「边缘变暗」（limb darkening）—— 球体边缘沿视线方向的等效光学路径更长、
 *      更暗，这正是真实星球与 Canvas 2D 版径向渐变的体积感来源，等效于原来要求的
 *      「内层深色球」效果，但不额外增加一个被完全遮挡的 draw call。
 *
 *   2) **星环/轨道飞出球体外面**
 *      根因：数据流管半径算到 `R*(1.02 + t*1.9)`（最远 2.9R），远远超出 1R 的球体。
 *      修法：**删掉数据流管**（用户没要求这个元素），改成贴在球面上的 5 条
 *      「表面数据弧」（半径恒为 1.004R），永远不会飞出球体轮廓。
 *
 *   3) **节点太小太暗**：半径放大 ~50%，pending 提亮 + 提不透明度。
 *   4) **整体发灰发白**：更深的背景/雾、大幅压低环境光与两盏点光、菲涅尔系数减半，
 *      并在 Bloom 之后补 `OutputPass` 做线性 → sRGB 转换（EffectComposer 不会自动做，
 *      缺了它整幅画面会偏灰、色饱和不足）。
 *   5) **气泡在背面时变透明像消失**：改为始终 opacity=1，背面只把边框/底色换成更暗的
 *      色以提示「在背面」。
 *
 * ---------------------------------------------------------------------------
 *
 * 视觉结构：实心球体（带边缘变暗）+ 菲涅尔外发光壳 + 12 条经线 + 4 条纬线 + 赤道线
 *   + 每任务一条纬线（承载 10 个环节节点）+ 活跃节点脉冲光环
 *   + 星空/尘埃粒子 + 5 条贴面数据弧 + UnrealBloom + OutputPass + DOM 气泡。
 */

import { useCallback, useEffect, useRef, useState, type CSSProperties, type MutableRefObject } from 'react';
import { Button, Tooltip } from 'antd';
import { PauseCircleOutlined, PlayCircleOutlined } from '@ant-design/icons';
import * as THREE from 'three';
import { EffectComposer } from 'three/examples/jsm/postprocessing/EffectComposer.js';
import { RenderPass } from 'three/examples/jsm/postprocessing/RenderPass.js';
import { UnrealBloomPass } from 'three/examples/jsm/postprocessing/UnrealBloomPass.js';
import { OutputPass } from 'three/examples/jsm/postprocessing/OutputPass.js';
import { STAGES, stageIndexOf, stageLabelOf, type PlanetTask } from './PlanetSphere';

/** 与 PlanetSphere（Canvas 2D 版）保持逐字段一致，方便 Auto 包装器互换。 */
interface Props {
  /** 运行中的任务（超过 MAX_GL_RINGS 时只画前 N 条纬线）。 */
  tasks: PlanetTask[];
  /** 自转是否暂停（暂停时冻结动画并保留最后一帧）。 */
  paused: boolean;
  /** 暂停/恢复自转。 */
  onTogglePause: () => void;
  /** 点击某个任务的节点 → 打开任务详情。 */
  onSelectTask?: (taskId: string) => void;
  /**
   * 悬停某个任务的节点 → 上报该任务 ID；离开上报 null。
   *
   * 大屏用它把「球上的任务」和「事件流的 tab」联动起来（悬停即跳到该任务的事件流）。
   * 只在命中任务**发生变化**时回调，不会每帧刷。
   */
  onHoverTask?: (taskId: string | null) => void;
}

/** 气泡内容摘要的最大长度（多个气泡同时显示，必须简短，否则互相压住）。 */
const BUBBLE_MSG_MAX = 26;
/** 相邻气泡的垂直最小间距（px）：小于它就往下推开，避免完全重叠。 */
const BUBBLE_MIN_GAP = 38;

// ---------- 几何与视觉常量 ----------

const TAU = Math.PI * 2;
/** 球体半径（世界单位）。 */
const GLOBE_R = 2.5;
/** 最多渲染的纬线条数（与 Canvas 版 MAX_RINGS 对齐）。 */
const MAX_GL_RINGS = 5;
/** 节点总数（= 流程环节数，单一数据源取自 PlanetSphere 的 STAGES）。 */
const STAGE_COUNT = STAGES.length;

/**
 * 纬线最大纬度（弧度），42°。
 *
 * 比 Canvas 2D 版的 56° 更收敛：本版相机在赤道上方俯视，±56° 的两条纬线会分别贴在
 * 球体正上方与正下方、几乎以「切面」角度对着相机，节点看不清。
 */
const MAX_LAT = (42 * Math.PI) / 180;
/**
 * 纬度铺满所需的「参考任务数」。
 *
 * 任务数 ≤ 本值时按比例收窄纬度（3 个任务 → ±31.5°，与需求里的 -32°/0°/+32° 一致），
 * 避免只有 2、3 个任务时纬线被推到球体两极、看起来稀疏。
 */
const LAT_REF_RINGS = 4;
/** 相邻纬线的相位差，让不同任务的节点错开，避免竖排对齐。 */
const RING_PHASE_STEP = 0.42;
/** 自转角速度（弧度/秒）：与 Canvas 版 SPIN_SECONDS=20（一圈 20s）对齐，切换渲染器不跳戏。 */
const SPIN_SPEED = TAU / 20;
/** 相机基准位置。 */
const CAM_BASE_Y = 2.7;
const CAM_Z = 9.1;
/** 气泡使用的字体栈（与 Canvas 版统一）。 */
const FONT_STACK =
  "-apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Microsoft YaHei', sans-serif";

/** 场景背景色（比 v1 的 0x05080f 更深，对齐 Canvas 2D 版的深蓝质感）。 */
const BG_COLOR = 0x03060d;

const COLOR_DONE = '#22c55e';
const COLOR_ACTIVE = '#38bdf8';
const COLOR_PENDING = '#33507a';

/** 节点本体半径（世界单位，约为球体半径的 6.4% / 3.8% / 2.8%）。 */
const NODE_RADIUS_ACTIVE = 0.16;
const NODE_RADIUS_DONE = 0.095;
const NODE_RADIUS_PENDING = 0.07;

/** 待执行节点颜色（v1 的 0x243b5c 太暗，在深色球体上几乎不可见）。 */
const PENDING_NODE_COLOR = 0x33507a;
/** 待执行节点不透明度。 */
const PENDING_NODE_OPACITY = 0.72;

/** 节点/纬线相对球面的外推系数（避免与不透明球面 z-fighting）。 */
const NODE_SURFACE_OFFSET = 1.022;
const RING_SURFACE_OFFSET = 1.018;
/** 表面数据弧的半径系数（恒贴球面，永远不会飞出球体轮廓）。 */
const ARC_SURFACE_OFFSET = 1.004;

// ---------- 类型 ----------

/** 单个环节节点的运行时状态（不进 React state，只在 rAF 循环里读写）。 */
interface NodeModel {
  /** 是否为「执行中」节点（脉冲 + 放大的光晕）。 */
  active: boolean;
  /** 环节序号 0..9。 */
  stageIdx: number;
  /** 任务组内的局部坐标（气泡投影用）。 */
  localPos: THREE.Vector3;
  /** 脉冲光环（仅 active 节点有）。 */
  pulse: THREE.Mesh | null;
  /** 脉冲相位累计时间。 */
  pulseT: number;
  /** 辉光精灵（done / active 节点有）。 */
  sprite: THREE.Sprite | null;
  /** 辉光精灵的基准缩放（脉冲时在此基准上做乘法，v1 直接覆盖成 1.05 导致光晕爆炸）。 */
  spriteBase: number;
}

/** 一条纬线（= 一个任务）的运行时状态。 */
interface RingModel {
  taskId: string;
  /** 当前环节序号；-1 表示任务已完成（10 个节点全绿）。 */
  activeIdx: number;
  nodes: NodeModel[];
}

/** `createStage` 需要的外部依赖（全部来自组件的 ref，保证循环里读到的都是最新值）。 */
interface StageOptions {
  wrap: HTMLDivElement;
  /** 气泡层容器：每个任务一个气泡 DOM 节点（由 createStage 按需创建/回收）。 */
  bubbleLayer: HTMLDivElement;
  pausedRef: MutableRefObject<boolean>;
  tasksRef: MutableRefObject<PlanetTask[]>;
  /** 当前悬停的任务 ID（组件写入；高亮对应气泡）。 */
  hoverRef: MutableRefObject<string | null>;
  /** 由 createStage 写入：唤醒已暂停的渲染循环（悬停高亮需要立即重绘一帧）。 */
  wakeRef: MutableRefObject<(() => void) | null>;
  /** 由 createStage 写入：任务数据变化时重建节点。 */
  syncRef: MutableRefObject<((next: PlanetTask[]) => void) | null>;
  /** 由 createStage 写入：屏幕坐标 → 命中的 taskId（null = 没点到节点）。 */
  pickRef: MutableRefObject<((clientX: number, clientY: number) => string | null) | null>;
  /** 致命错误上报（WebGL 不可用 / context lost / 渲染异常）。 */
  fail: (error: unknown) => void;
}

// ---------- Bloom 后处理参数（集中在这里，方便调参）----------

/** Bloom 强度：只给节点/亮线加一圈柔光，不把球体本身糊白。 */
const BLOOM_STRENGTH = 0.38;
/** Bloom 扩散半径。 */
const BLOOM_RADIUS = 0.55;
/**
 * Bloom 亮度阈值（线性空间亮度）。
 *
 * 0.72 ≈ 只有「执行中」的白色节点内核（亮度 1.0）与其辉光能越过阈值；
 * 球体本体亮度约 0.03、任务纬线约 0.3，都不会发光 —— 这是「实心球体」的关键。
 */
const BLOOM_THRESHOLD = 0.72;

// ---------- 纯函数工具 ----------

/** `#rrggbb` → three.js 颜色整数；非法值回退到 fallback。 */
function hexToInt(hex: string, fallback: number): number {
  const match = /^#?([0-9a-f]{6})$/i.exec(hex.trim());
  if (!match) return fallback;
  return Number.parseInt(match[1], 16);
}

/** 数值夹取。 */
function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

/**
 * 事件摘要压缩：压掉换行、截断到 max 个字符。
 *
 * 多个气泡同时出现在球面上时空间非常有限，长 message 会把气泡撑成一大块，
 * 所以这里统一截断（完整内容仍在右侧事件流里）。
 */
function summarize(text: string, max: number): string {
  const clean = text.replace(/\s+/g, ' ').trim();
  if (clean.length <= max) return clean;
  return `${clean.slice(0, max)}…`;
}

/** 第 i 条纬线的纬度（弧度）：在 -spread..spread 之间均分。 */
function ringLat(index: number, total: number): number {
  if (total <= 1) return 0;
  // 任务少时收窄纬度铺开范围，避免纬线被顶到两极。
  const spread = MAX_LAT * Math.min(1, total / LAT_REF_RINGS);
  return -spread + (2 * spread * index) / (total - 1);
}

/** 第 i 条纬线的相位偏移（弧度）。 */
function ringPhase(index: number): number {
  return index * RING_PHASE_STEP;
}

/**
 * 生成径向渐变发光贴图（节点光晕 / 尘埃精灵共用）。
 * 调用方负责最终 `texture.dispose()` —— 这里返回的贴图会随场景一起被回收。
 */
function makeGlowTexture(): THREE.CanvasTexture {
  const size = 128;
  const canvas = document.createElement('canvas');
  canvas.width = size;
  canvas.height = size;
  const ctx = canvas.getContext('2d');
  const texture = new THREE.CanvasTexture(canvas);
  texture.colorSpace = THREE.SRGBColorSpace;
  if (!ctx) return texture;
  const gradient = ctx.createRadialGradient(size / 2, size / 2, 0, size / 2, size / 2, size / 2);
  gradient.addColorStop(0, 'rgba(255,255,255,1)');
  gradient.addColorStop(0.25, 'rgba(255,255,255,0.55)');
  gradient.addColorStop(0.55, 'rgba(255,255,255,0.14)');
  gradient.addColorStop(1, 'rgba(255,255,255,0)');
  ctx.fillStyle = gradient;
  ctx.fillRect(0, 0, size, size);
  texture.needsUpdate = true;
  return texture;
}

/**
 * 给 MeshPhongMaterial 注入「边缘变暗」（limb darkening）。
 *
 * 为什么需要：一个只有环境光 + 点光的标准球体，边缘和中心一样亮，投影到屏幕上就是
 * 一个「扁平的圆盘」；真实星球（以及 Canvas 2D 版的径向渐变）在边缘更暗 —— 因为视线
 * 穿过大气层的等效路径更长。把这个衰减乘到 `outgoingLight` 上，就能得到「实心球体 +
 * 明暗渐变」的体积感，也顺带解决了原来「空心光圈」里内侧显得透明的问题。
 *
 * 实现：往 three 的 shader chunk 里做字符串注入。
 *   - 顶点：算 `N·V`（表面法线与视线方向夹角的余弦），中心 ≈1、边缘 ≈0；
 *   - 片元：`outgoingLight *= mix(limbFloor, 1, pow(N·V, power))`。
 *
 * @param material  目标材质（必须是 MeshPhongMaterial，chunk 名不同则不生效）
 * @param limbFloor 边缘处保留的亮度比例（0.28 = 边缘压暗到 28%）
 * @param power     衰减曲线指数（越大越集中在最外沿）
 */
function applyLimbShading(
  material: THREE.MeshPhongMaterial,
  limbFloor: number,
  power: number,
): void {
  const VERT_DECL = '#include <common>\nvarying float vRsiLimb;';
  const VERT_COMPUTE = `#include <project_vertex>
    {
      vec4 rsiWorldPos = modelMatrix * vec4(transformed, 1.0);
      vec3 rsiWorldNormal = normalize(mat3(modelMatrix) * objectNormal);
      vec3 rsiViewDir = normalize(cameraPosition - rsiWorldPos.xyz);
      vRsiLimb = clamp(dot(rsiWorldNormal, rsiViewDir), 0.0, 1.0);
    }`;
  const FRAG_DECL = '#include <common>\nvarying float vRsiLimb;';
  const FRAG_APPLY = `outgoingLight *= mix(${limbFloor.toFixed(3)}, 1.0, pow(clamp(vRsiLimb, 0.0, 1.0), ${power.toFixed(2)}));
    #include <opaque_fragment>`;

  material.onBeforeCompile = (shader) => {
    shader.vertexShader = shader.vertexShader
      .replace('#include <common>', VERT_DECL)
      .replace('#include <project_vertex>', VERT_COMPUTE);
    shader.fragmentShader = shader.fragmentShader
      .replace('#include <common>', FRAG_DECL)
      .replace('#include <opaque_fragment>', FRAG_APPLY);
  };
  // 让 three 按「同一份注入代码」缓存 program，避免与其他 Phong 材质串用。
  material.customProgramCacheKey = () => `rsi-limb:${limbFloor}:${power}`;
}

/**
 * 递归释放一棵子树占用的 GPU 资源。
 *
 * WebGL 最大的坑就是「删了 DOM 但没删 GPU 资源」—— 反复挂载/卸载会累积
 * 显存并最终触发 context lost，所以这里把 geometry / material / texture
 * 全部收集去重后统一 dispose（去重是为了避免同一份材质被 dispose 多次）。
 */
function disposeSubtree(root: THREE.Object3D): void {
  const geometries = new Set<THREE.BufferGeometry>();
  const materials = new Set<THREE.Material>();
  const textures = new Set<THREE.Texture>();

  root.traverse((object) => {
    const renderable = object as THREE.Mesh;
    if (renderable.geometry instanceof THREE.BufferGeometry) geometries.add(renderable.geometry);
    const material = renderable.material;
    if (Array.isArray(material)) {
      material.forEach((item) => {
        if (item instanceof THREE.Material) materials.add(item);
      });
    } else if (material instanceof THREE.Material) {
      materials.add(material);
    }
  });

  materials.forEach((material) => {
    // 收集材质上挂的所有贴图（map / alphaMap / emissiveMap / envMap…）。
    Object.values(material as unknown as Record<string, unknown>).forEach((value) => {
      if (value instanceof THREE.Texture) textures.add(value);
    });
    if (material instanceof THREE.ShaderMaterial) {
      Object.values(material.uniforms).forEach((uniform) => {
        if (uniform.value instanceof THREE.Texture) textures.add(uniform.value);
      });
    }
  });

  textures.forEach((texture) => texture.dispose());
  materials.forEach((material) => material.dispose());
  geometries.forEach((geometry) => geometry.dispose());
}

/** 点光源/环境光之外的通用发光粒子场（星空 / 近景尘埃）。 */
function makeStars(count: number, radius: number): THREE.Points {
  const positions = new Float32Array(count * 3);
  for (let i = 0; i < count; i++) {
    const theta = 2 * Math.PI * Math.random();
    const phi = Math.acos(2 * Math.random() - 1);
    const r = radius * (0.75 + Math.random() * 0.5);
    positions[i * 3] = r * Math.sin(phi) * Math.cos(theta);
    positions[i * 3 + 1] = r * Math.sin(phi) * Math.sin(theta);
    positions[i * 3 + 2] = r * Math.cos(phi);
  }
  const geometry = new THREE.BufferGeometry();
  geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3));
  const material = new THREE.PointsMaterial({
    color: 0x8fb8e0,
    size: 0.055,
    transparent: true,
    opacity: 0.7,
    sizeAttenuation: true,
    blending: THREE.AdditiveBlending,
    depthWrite: false,
  });
  return new THREE.Points(geometry, material);
}

/**
 * 构造「贴着球面」的数据弧（大圆）。
 *
 * v1 用 TubeGeometry 沿 `R*(1.02..2.9)` 生成流线，最远达 2.9R，屏幕上就是几条飞出
 * 球体的断轨。这里改成半径为 R*ARC_SURFACE_OFFSET 的大圆折线：一半在球面前方（可见），
 * 一半被不透明球体遮挡 —— 天然贴合球面，永远不会出现在轮廓之外。
 */
function makeSurfaceArc(radius: number, tiltX: number, tiltZ: number, segments: number): THREE.Line {
  const points: THREE.Vector3[] = [];
  for (let i = 0; i <= segments; i++) {
    const angle = (i / segments) * TAU;
    points.push(new THREE.Vector3(Math.cos(angle) * radius, 0, Math.sin(angle) * radius));
  }
  const geometry = new THREE.BufferGeometry().setFromPoints(points);
  const material = new THREE.LineBasicMaterial({
    color: 0x1b4f70,
    transparent: true,
    opacity: 0.1,
    blending: THREE.AdditiveBlending,
    depthWrite: false,
  });
  const line = new THREE.Line(geometry, material);
  line.rotation.set(tiltX, 0, tiltZ);
  return line;
}

/** 任务集合 → 几何签名。只包含影响「节点几何」的字段，进度/消息变化不触发重建。 */
function geometrySignature(list: PlanetTask[]): string {
  return list
    .slice(0, MAX_GL_RINGS)
    .map((task) => `${task.taskId}:${task.stage}:${task.round}:${task.finished ? 1 : 0}:${task.color}`)
    .join('|');
}

// ---------- 场景构建 ----------

/**
 * 构建整个 three.js 舞台并启动 rAF 循环，返回 teardown（幂等）。
 *
 * 抛错策略：只有 `new THREE.WebGLRenderer()` 会同步抛错（无 WebGL 上下文），
 * 此时尚未分配任何资源，由调用方 catch 后上报 fatal；渲染期异常在循环内捕获。
 */
function createStage(options: StageOptions): () => void {
  const {
    wrap,
    bubbleLayer,
    pausedRef,
    tasksRef,
    hoverRef,
    wakeRef,
    syncRef,
    pickRef,
    fail,
  } = options;

  // ===== 1. 渲染器（最先创建：失败即无资源泄漏）=====
  const renderer = new THREE.WebGLRenderer({
    antialias: true,
    alpha: false,
    powerPreference: 'high-performance',
  });
  const maxDpr = (): number => Math.min(window.devicePixelRatio || 1, 2);
  renderer.setPixelRatio(maxDpr());
  renderer.setClearColor(BG_COLOR, 1);
  // 不做色调映射：让节点/纬线的颜色与 Canvas 2D 版的 hex 值保持一致（ACES 会把深蓝压灰）。
  renderer.toneMapping = THREE.NoToneMapping;

  const canvas = renderer.domElement;
  canvas.style.display = 'block';
  canvas.style.width = '100%';
  canvas.style.height = '100%';
  canvas.style.cursor = 'default';
  canvas.style.touchAction = 'manipulation';
  wrap.appendChild(canvas);

  // ===== 2. 场景 / 相机 / 光照 =====
  const scene = new THREE.Scene();
  // 0.028（v1 是 0.055）：v1 雾太浓，远处星点与球体边缘被雾色「洗白」成灰调。
  scene.fog = new THREE.FogExp2(BG_COLOR, 0.028);

  const camera = new THREE.PerspectiveCamera(46, 1, 0.1, 200);
  camera.position.set(0, CAM_BASE_Y, CAM_Z);
  camera.lookAt(0, 0, 0);

  // 环境光 1.25 → 0.45：v1 环境光把整个球体「抬起」成灰蓝平板，失去明暗对比。
  scene.add(new THREE.AmbientLight(0x2c4066, 0.45));

  // 主光（右上，青蓝）55 —— 负责球体的主要明暗关系。
  const keyLight = new THREE.PointLight(0x22d3ee, 55, 40, 2);
  keyLight.position.set(5, 6, 6);
  scene.add(keyLight);

  // 补光（左前下方，紫）45 —— 强度沿用「轮廓光」的 45，但位置从「左后」挪到「左前」：
  // 左后的光只会照亮被球体挡住的背面（等于没开），球体左下角会黑成一片；
  // 挪到左前才能给暗部一层淡紫色过渡，体积感才立得住。
  const rimLight = new THREE.PointLight(0xa78bfa, 45, 40, 2);
  rimLight.position.set(-5.6, -1.4, 3.8);
  scene.add(rimLight);

  // 球心补光：让球体内部有一点自发光感（不做透视，只提亮整体底色）。
  const coreLight = new THREE.PointLight(0x22d3ee, 9, 12, 2);
  scene.add(coreLight);

  // ===== 3. 球体：实心内核 + 菲涅尔发光壳 =====
  const globeGroup = new THREE.Group();
  scene.add(globeGroup);

  // 3.1 实心球体：完全不透明（v1 的 opacity 0.94 让球看起来是「透」的）。
  const bodyGeometry = new THREE.SphereGeometry(GLOBE_R, 96, 64);
  const bodyMaterial = new THREE.MeshPhongMaterial({
    color: 0x122a4a,
    emissive: 0x0a1c33,
    emissiveIntensity: 1.7,
    specular: 0x255f7c,
    shininess: 62,
  });
  // 边缘压暗到 36%：形成「中心偏亮 → 边缘深沉」的体积感（等价于 2D 版的径向渐变）。
  applyLimbShading(bodyMaterial, 0.36, 1.9);
  const bodyMesh = new THREE.Mesh(bodyGeometry, bodyMaterial);
  globeGroup.add(bodyMesh);

  // 3.2 菲涅尔外发光壳（BackSide + 加色）：只有球体轮廓外的一圈薄光，
  //     被不透明球体 depth-test 挡住内部，因此不会再把球心糊成白团。
  const glowMaterial = new THREE.ShaderMaterial({
    uniforms: {
      uColor: { value: new THREE.Color(0x2fd0ec) },
      uIntensity: { value: 1.0 },
      uAlpha: { value: 0.55 },
    },
    vertexShader: /* glsl */ `
      varying vec3 vNormal;
      varying vec3 vViewDir;
      void main() {
        vNormal = normalize(normalMatrix * normal);
        vec4 mv = modelViewMatrix * vec4(position, 1.0);
        vViewDir = normalize(-mv.xyz);
        gl_Position = projectionMatrix * mv;
      }
    `,
    fragmentShader: /* glsl */ `
      uniform vec3 uColor;
      uniform float uIntensity;
      uniform float uAlpha;
      varying vec3 vNormal;
      varying vec3 vViewDir;
      void main() {
        float fres = pow(1.0 - abs(dot(vNormal, vViewDir)), 2.6);
        gl_FragColor = vec4(uColor, fres * uAlpha * uIntensity);
      }
    `,
    transparent: true,
    blending: THREE.AdditiveBlending,
    side: THREE.BackSide,
    depthWrite: false,
  });
  globeGroup.add(
    new THREE.Mesh(new THREE.SphereGeometry(GLOBE_R * 1.03, 64, 48), glowMaterial),
  );

  // ===== 4. 经线 + 赤道（贴在球面上的装饰，营造球体曲率）=====
  const wireGroup = new THREE.Group();
  globeGroup.add(wireGroup);
  const WIRE_R = GLOBE_R * 1.003;
  for (let i = 0; i < 12; i++) {
    const points: THREE.Vector3[] = [];
    const phi = (i / 12) * Math.PI;
    for (let j = 0; j <= 64; j++) {
      const theta = (j / 64) * TAU;
      points.push(
        new THREE.Vector3(
          Math.sin(theta) * Math.cos(phi) * WIRE_R,
          Math.cos(theta) * WIRE_R,
          Math.sin(theta) * Math.sin(phi) * WIRE_R,
        ),
      );
    }
    const geometry = new THREE.BufferGeometry().setFromPoints(points);
    const material = new THREE.LineBasicMaterial({
      color: 0x1e3a5f,
      transparent: true,
      opacity: 0.2,
      blending: THREE.AdditiveBlending,
      depthWrite: false,
    });
    wireGroup.add(new THREE.Line(geometry, material));
  }
  /**
   * 把一条「贴着球面的纬线」加进线框组。
   *
   * 三维里球体是不透明的，任务纬线的后半圈会被正确遮挡 —— 结果就是每条轨道看起来
   * 只剩靠近轮廓的一小段，球面中间空荡荡。补几条低透明度的经纬网把球面填满，
   * 既提供了曲率线索，又不会像「透视背面」那样显得穿帮。
   */
  const addLatitudeCircle = (latDeg: number, color: number, opacity: number): void => {
    const lat = THREE.MathUtils.degToRad(latDeg);
    const r = Math.cos(lat) * WIRE_R;
    const y = Math.sin(lat) * WIRE_R;
    const points: THREE.Vector3[] = [];
    for (let j = 0; j <= 96; j++) {
      const theta = (j / 96) * TAU;
      points.push(new THREE.Vector3(Math.cos(theta) * r, y, Math.sin(theta) * r));
    }
    const geometry = new THREE.BufferGeometry().setFromPoints(points);
    const material = new THREE.LineBasicMaterial({
      color,
      transparent: true,
      opacity,
      blending: THREE.AdditiveBlending,
      depthWrite: false,
    });
    wireGroup.add(new THREE.Line(geometry, material));
  };
  // 球面经纬网（低调的「科技球」质感，替代 v1 那层把整球糊灰的 12 条强经线）
  addLatitudeCircle(-46, 0x1b3557, 0.13);
  addLatitudeCircle(-23, 0x1b3557, 0.13);
  addLatitudeCircle(23, 0x1b3557, 0.13);
  addLatitudeCircle(46, 0x1b3557, 0.13);
  // 赤道参考线（比其它纬线亮一点，作为「平台赤道」）
  addLatitudeCircle(0, 0x2c6f96, 0.24);

  // ===== 5. 表面数据弧（替代 v1 会飞出球体的数据流管）=====
  const arcGroup = new THREE.Group();
  globeGroup.add(arcGroup);
  const ARC_R = GLOBE_R * ARC_SURFACE_OFFSET;
  for (let i = 0; i < 5; i++) {
    const tiltX = THREE.MathUtils.degToRad(-48 + i * 24);
    const tiltZ = THREE.MathUtils.degToRad(i * 37);
    arcGroup.add(makeSurfaceArc(ARC_R, tiltX, tiltZ, 128));
  }

  // ===== 6. 任务纬线 + 环节节点（随 tasks prop 重建）=====
  const taskGroup = new THREE.Group();
  globeGroup.add(taskGroup);

  let rings: RingModel[] = [];
  let pickables: THREE.Mesh[] = [];
  let ringSignature = '';
  const raycaster = new THREE.Raycaster();

  /** 清空一棵子树并释放其 GPU 资源。 */
  const clearGroup = (group: THREE.Group): void => {
    for (let i = group.children.length - 1; i >= 0; i--) {
      const child = group.children[i];
      group.remove(child);
      disposeSubtree(child);
    }
  };

  const buildTasks = (list: PlanetTask[]): void => {
    clearGroup(taskGroup);
    rings = [];
    pickables = [];

    // 每次重建都新建一份光晕贴图：旧贴图随旧子树一起被 dispose，避免共享泄漏。
    const glowTexture = makeGlowTexture();
    const visible = list.slice(0, MAX_GL_RINGS);

    visible.forEach((task, taskIndex) => {
      const lat = ringLat(taskIndex, visible.length);
      const phase = ringPhase(taskIndex);
      const latRadius = GLOBE_R * Math.cos(lat);
      const y = GLOBE_R * Math.sin(lat);
      const colorInt = hexToInt(task.color, 0x38bdf8);
      const activeIdx = task.finished ? -1 : clamp(stageIndexOf(task.stage), 0, STAGE_COUNT - 1);

      // --- 该任务的纬线（外推到 1.008R，避免与球面 z-fighting）---
      const linePoints: THREE.Vector3[] = [];
      const SEGMENTS = 160;
      const ringR = latRadius * RING_SURFACE_OFFSET;
      const ringY = y * RING_SURFACE_OFFSET;
      for (let k = 0; k <= SEGMENTS; k++) {
        const t = (k / SEGMENTS) * TAU + phase;
        linePoints.push(new THREE.Vector3(Math.cos(t) * ringR, ringY, Math.sin(t) * ringR));
      }
      const lineGeometry = new THREE.BufferGeometry().setFromPoints(linePoints);
      const lineMaterial = new THREE.LineBasicMaterial({
        color: colorInt,
        transparent: true,
        opacity: task.finished ? 0.34 : 0.66,
        blending: THREE.AdditiveBlending,
        depthWrite: false,
      });
      taskGroup.add(new THREE.Line(lineGeometry, lineMaterial));

      // --- 10 个环节节点 ---
      const nodes: NodeModel[] = [];
      const nodeR = latRadius * NODE_SURFACE_OFFSET;
      const nodeY = y * NODE_SURFACE_OFFSET;
      for (let k = 0; k < STAGE_COUNT; k++) {
        const angle = phase + (TAU * k) / STAGE_COUNT;
        const localPos = new THREE.Vector3(Math.cos(angle) * nodeR, nodeY, Math.sin(angle) * nodeR);
        const done = task.finished || (activeIdx >= 0 && k < activeIdx);
        const active = !task.finished && k === activeIdx;
        const size = active
          ? NODE_RADIUS_ACTIVE
          : done
            ? NODE_RADIUS_DONE
            : NODE_RADIUS_PENDING;

        // 节点本体
        const nodeGeometry = new THREE.SphereGeometry(size, active ? 24 : 16, active ? 18 : 12);
        const nodeColor = active ? 0xffffff : done ? colorInt : PENDING_NODE_COLOR;
        const nodeOpacity = active ? 1 : done ? 1 : PENDING_NODE_OPACITY;
        const nodeMaterial = new THREE.MeshBasicMaterial({
          color: nodeColor,
          transparent: nodeOpacity < 1,
          opacity: nodeOpacity,
        });
        const node = new THREE.Mesh(nodeGeometry, nodeMaterial);
        node.position.copy(localPos);
        taskGroup.add(node);

        // 辉光精灵（done / active）
        let sprite: THREE.Sprite | null = null;
        let spriteBase = 0;
        if (done || active) {
          const spriteMaterial = new THREE.SpriteMaterial({
            map: glowTexture,
            color: colorInt,
            transparent: true,
            opacity: active ? 0.9 : 0.5,
            blending: THREE.AdditiveBlending,
            depthWrite: false,
          });
          sprite = new THREE.Sprite(spriteMaterial);
          // 光晕尺寸按「球体半径的比例」给，避免小面板里光晕比节点大一个数量级。
          spriteBase = active ? 0.6 : 0.3;
          sprite.scale.set(spriteBase, spriteBase, 1);
          sprite.position.copy(localPos);
          taskGroup.add(sprite);
        }

        // 活跃节点的脉冲光环
        let pulse: THREE.Mesh | null = null;
        if (active) {
          const pulseGeometry = new THREE.RingGeometry(0.19, 0.205, 48);
          const pulseMaterial = new THREE.MeshBasicMaterial({
            color: colorInt,
            transparent: true,
            opacity: 0.85,
            side: THREE.DoubleSide,
            blending: THREE.AdditiveBlending,
            depthWrite: false,
          });
          pulse = new THREE.Mesh(pulseGeometry, pulseMaterial);
          pulse.position.copy(localPos);
          pulse.lookAt(localPos.clone().multiplyScalar(2));
          taskGroup.add(pulse);
        }

        // 命中代理：不可见但可 raycast（material.visible=false 时渲染器会跳过它）
        const hitGeometry = new THREE.SphereGeometry(Math.max(0.2, size * 1.7), 8, 6);
        const hitMaterial = new THREE.MeshBasicMaterial({ visible: false });
        const hitMesh = new THREE.Mesh(hitGeometry, hitMaterial);
        hitMesh.position.copy(localPos);
        hitMesh.userData['taskId'] = task.taskId;
        taskGroup.add(hitMesh);
        pickables.push(hitMesh);

        nodes.push({
          active,
          stageIdx: k,
          localPos,
          pulse,
          pulseT: Math.random() * 1.6,
          sprite,
          spriteBase,
        });
      }

      rings.push({ taskId: task.taskId, activeIdx, nodes });
    });

    ringSignature = geometrySignature(list);
    dirty = true;
  };

  // ===== 7. 星空 / 尘埃 =====
  const stars = makeStars(1800, 26);
  scene.add(stars);

  const dust = makeStars(380, 5.6);
  if (dust.material instanceof THREE.PointsMaterial) {
    dust.material.size = 0.026;
    dust.material.color.set(0x22d3ee);
    // v1 是 0.45，再加上 420 颗粒子会形成一层"白雾"，把球体冲淡成灰调。
    dust.material.opacity = 0.2;
  }
  scene.add(dust);

  // ===== 8. 后处理：UnrealBloom（收紧）+ OutputPass（线性 → sRGB）=====
  const composer = new EffectComposer(renderer);
  composer.addPass(new RenderPass(scene, camera));
  const bloomPass = new UnrealBloomPass(
    new THREE.Vector2(wrap.clientWidth || 1, wrap.clientHeight || 1),
    BLOOM_STRENGTH,
    BLOOM_RADIUS,
    BLOOM_THRESHOLD,
  );
  composer.addPass(bloomPass);
  // EffectComposer 渲染链**不会**自动做输出色彩空间转换；缺了 OutputPass，
  // 画面会停留在线性空间 —— 表现就是整幅图发灰、蓝色不足（v1 的「发灰发白」之一）。
  const outputPass = new OutputPass();
  composer.addPass(outputPass);

  // ===== 9. 尺寸自适应 =====
  // 循环状态提前声明：applySize / buildTasks 都会写 dirty（TDZ 安全）
  let rafId = 0;
  let lastTs = 0;
  let elapsed = 0;
  /** 暂停时只有「需要重绘」才 render，避免空转耗电。 */
  let dirty = true;

  let width = 0;
  let height = 0;
  const applySize = (): void => {
    const rect = wrap.getBoundingClientRect();
    const nextW = Math.max(1, Math.floor(rect.width));
    const nextH = Math.max(1, Math.floor(rect.height));
    if (nextW < 40 || nextH < 40) return;
    width = nextW;
    height = nextH;
    const dpr = maxDpr();
    camera.aspect = nextW / nextH;
    camera.updateProjectionMatrix();
    renderer.setPixelRatio(dpr);
    renderer.setSize(nextW, nextH, false);
    composer.setPixelRatio(dpr);
    composer.setSize(nextW, nextH);
    dirty = true;
  };
  applySize();

  const resizeObserver = new ResizeObserver(() => applySize());
  resizeObserver.observe(wrap);

  // ===== 10. 交互：raycaster 拾取 + 点击回调 =====
  const ndc = new THREE.Vector2();
  const pickAt = (clientX: number, clientY: number): string | null => {
    if (pickables.length === 0) return null;
    const rect = wrap.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return null;
    ndc.set(
      ((clientX - rect.left) / rect.width) * 2 - 1,
      -(((clientY - rect.top) / rect.height) * 2 - 1),
    );
    // 保证矩阵是最新的（暂停时可能在两帧之间点击）
    scene.updateMatrixWorld();
    camera.updateMatrixWorld();
    raycaster.setFromCamera(ndc, camera);
    const hits = raycaster.intersectObjects(pickables, false);
    const globeCenter = new THREE.Vector3();
    globeGroup.getWorldPosition(globeCenter);
    const camDir = new THREE.Vector3();
    const normal = new THREE.Vector3();
    for (const hit of hits) {
      // 背面（被球体挡住）的节点不可点
      normal.copy(hit.point).sub(globeCenter).normalize();
      camDir.copy(camera.position).sub(hit.point).normalize();
      if (camDir.dot(normal) <= 0.02) continue;
      const taskId = hit.object.userData['taskId'];
      return typeof taskId === 'string' ? taskId : null;
    }
    return null;
  };
  pickRef.current = pickAt;
  // 暂停态下悬停要能立即看到高亮 → 允许外部「唤醒」一帧
  wakeRef.current = (): void => {
    dirty = true;
  };

  syncRef.current = (next: PlanetTask[]): void => {
    // 数据变化 → 即便处于暂停也刷一帧（否则气泡里的环节/轮次/摘要会停在旧值）
    dirty = true;
    if (geometrySignature(next) === ringSignature) return;
    buildTasks(next);
  };

  // ===== 11. 气泡（DOM 覆盖层跟随 3D 投影，**每个任务一个**）=====
  //
  // v2 之前这里只有一个 bubbleEl：取 updatedAt 最新的那个任务，导致「球上正在执行的
  // 任务状态只有一个展示」，其它任务的活跃节点只有脉冲光环、没有可读文字。
  // 现在改为「每条纬线一个独立气泡」：
  //   - 位置由该任务当前活跃节点的 3D → 屏幕投影决定；
  //   - 内容精简（任务名 · 第N轮 · 环节 + 一行摘要），否则多个气泡必然互相压住；
  //   - 防重叠：相邻气泡在 x 相近时按 y 升序往下推开，再从底部回收避免越界；
  //   - 背面气泡不隐藏，只把不透明度降到 0.45；
  //   - 悬停某任务 → 该气泡高亮放大、其余变淡。
  interface BubbleNode {
    el: HTMLDivElement;
    nameEl: HTMLSpanElement;
    metaEl: HTMLSpanElement;
    dotEl: HTMLSpanElement;
    msgEl: HTMLDivElement;
    // 缓存上一次写入的值，避免每帧写 DOM（写样式会触发样式重算）
    name: string;
    meta: string;
    msg: string;
    color: string;
    opacity: string;
    transform: string;
    border: string;
    z: string;
  }

  const bubbles = new Map<string, BubbleNode>();

  const createBubble = (taskId: string): BubbleNode => {
    const el = document.createElement('div');
    el.dataset['rsiBubble'] = '1';
    el.dataset['rsiTaskId'] = taskId;
    el.style.cssText = [
      'position:absolute',
      'left:0',
      'top:0',
      'z-index:3',
      'pointer-events:none',
      'padding:3px 8px 4px',
      'border-radius:6px',
      'background:rgba(8,20,38,0.9)',
      'border:1px solid rgba(34,211,238,0.42)',
      'box-shadow:0 0 14px rgba(34,211,238,0.16)',
      'backdrop-filter:blur(6px)',
      'transform:translate(-50%,-100%)',
      'transition:opacity .2s ease, transform .2s ease, border-color .2s ease',
      'opacity:0',
      `font-family:${FONT_STACK}`,
      'max-width:214px',
      'white-space:nowrap',
    ].join(';');

    const head = document.createElement('div');
    head.style.cssText =
      'display:flex;align-items:center;gap:5px;font-size:10.5px;font-weight:600;line-height:1.35;';
    const dotEl = document.createElement('span');
    dotEl.style.cssText = 'width:5px;height:5px;border-radius:50%;flex:0 0 auto;';
    const nameEl = document.createElement('span');
    nameEl.style.cssText = 'overflow:hidden;text-overflow:ellipsis;white-space:nowrap;';
    const metaEl = document.createElement('span');
    metaEl.style.cssText = 'font-weight:500;color:rgba(147,163,189,0.95);flex:0 0 auto;';
    head.appendChild(dotEl);
    head.appendChild(nameEl);
    head.appendChild(metaEl);

    const msgEl = document.createElement('div');
    msgEl.style.cssText =
      'font-size:9.5px;color:rgba(147,163,189,0.9);line-height:1.3;margin-top:1px;overflow:hidden;text-overflow:ellipsis;max-width:200px;';

    el.appendChild(head);
    el.appendChild(msgEl);
    bubbleLayer.appendChild(el);

    const node: BubbleNode = {
      el,
      nameEl,
      metaEl,
      dotEl,
      msgEl,
      name: '',
      meta: '',
      msg: '',
      color: '',
      opacity: '',
      transform: '',
      border: '',
      z: '',
    };
    bubbles.set(taskId, node);
    return node;
  };

  /** 设置元素样式（值未变则跳过，减少样式重算）。 */
  const setStyle = (
    node: BubbleNode,
    key: 'opacity' | 'transform' | 'border' | 'z',
    value: string,
  ): void => {
    if (node[key] === value) return;
    node[key] = value;
    if (key === 'border') node.el.style.border = value;
    else if (key === 'z') node.el.style.zIndex = value;
    else if (key === 'opacity') node.el.style.opacity = value;
    else node.el.style.transform = value;
  };

  const tmpVec = new THREE.Vector3();
  const tmpWorld = new THREE.Vector3();
  const tmpCamDir = new THREE.Vector3();
  const tmpNormal = new THREE.Vector3();

  interface BubblePlacement {
    task: PlanetTask;
    x: number;
    y: number;
    back: boolean;
    node: BubbleNode;
  }

  const updateBubbles = (): void => {
    if (width < 40 || height < 40) return;
    const visible = tasksRef.current.slice(0, MAX_GL_RINGS);
    const hovered = hoverRef.current;
    const placements: BubblePlacement[] = [];
    const present = new Set<string>();

    for (const task of visible) {
      const ring = rings.find((item) => item.taskId === task.taskId);
      if (!ring || ring.nodes.length === 0) continue;
      // 跟随「当前执行节点」；已完成的环形状态没有 active 节点，就用最后一个环节。
      const anchor = ring.nodes.find((node) => node.active) ?? ring.nodes[ring.nodes.length - 1];

      tmpWorld.copy(anchor.localPos).applyMatrix4(taskGroup.matrixWorld);
      tmpCamDir.copy(camera.position).sub(tmpWorld).normalize();
      tmpNormal.copy(tmpWorld).sub(globeGroup.position).normalize();
      const facing = tmpCamDir.dot(tmpNormal);

      tmpVec.copy(tmpWorld).project(camera);
      if (tmpVec.z >= 1) continue; // 在相机背后（理论上不会发生，保险）

      present.add(task.taskId);
      placements.push({
        task,
        x: clamp((tmpVec.x * 0.5 + 0.5) * width, 78, Math.max(78, width - 78)),
        y: clamp((-tmpVec.y * 0.5 + 0.5) * height, 46, Math.max(46, height - 14)),
        back: facing <= 0.12,
        node: bubbles.get(task.taskId) ?? createBubble(task.taskId),
      });
    }

    // 收掉不再可见的任务气泡（任务结束 / 被挤出前 5 条纬线）
    bubbles.forEach((node, taskId) => {
      if (present.has(taskId)) return;
      node.el.remove();
      bubbles.delete(taskId);
    });

    // 防重叠①：按 y 升序，x 相近的两个气泡若挤在一起就往下推开
    placements.sort((a, b) => a.y - b.y);
    for (let i = 1; i < placements.length; i++) {
      const prev = placements[i - 1];
      const cur = placements[i];
      // 190 ≈ 气泡最大宽度（214）的可见部分：水平有交叠就认为会互相遮挡
      if (Math.abs(cur.x - prev.x) < 190 && cur.y - prev.y < BUBBLE_MIN_GAP) {
        cur.y = prev.y + BUBBLE_MIN_GAP;
      }
    }
    // 防重叠②：从底部往上回收，避免被推到底部之外（容器 overflow:hidden 会裁掉）
    for (let i = placements.length - 1; i >= 0; i--) {
      const limit = height - 12;
      if (placements[i].y > limit) placements[i].y = limit;
      if (i > 0 && placements[i].y - placements[i - 1].y < BUBBLE_MIN_GAP) {
        placements[i - 1].y = placements[i].y - BUBBLE_MIN_GAP;
      }
    }
    // 防重叠③：顶到画面上沿时再压回去（极端情况：5 个气泡挤在同一列）
    for (let i = 0; i < placements.length; i++) {
      if (placements[i].y < 28) placements[i].y = 28;
    }

    for (const placement of placements) {
      const { node, task } = placement;
      const hot = hovered !== null && hovered === task.taskId;
      const dim = hovered !== null && !hot;

      // 背面：不隐藏，只降透明度（v1 直接 opacity=0，看起来像气泡丢了）
      setStyle(node, 'opacity', placement.back ? (hot ? '0.8' : '0.45') : dim ? '0.66' : '1');
      setStyle(node, 'transform', `translate(-50%,-100%) scale(${hot ? 1.09 : 1})`);
      setStyle(
        node,
        'border',
        hot
          ? `1px solid ${task.color}`
          : placement.back
            ? '1px solid rgba(30,58,95,0.9)'
            : '1px solid rgba(34,211,238,0.42)',
      );
      setStyle(node, 'z', hot ? '5' : '3');
      node.el.style.left = `${Math.round(placement.x)}px`;
      node.el.style.top = `${Math.round(placement.y)}px`;
      node.el.dataset['rsiBack'] = placement.back ? '1' : '0';
      node.el.dataset['rsiHot'] = hot ? '1' : '0';

      // 内容精简：`任务名 · 第N轮 · 环节` + 一行摘要
      const name = task.title;
      const meta = `· ${task.round > 0 ? `第${task.round}轮 · ` : ''}${stageLabelOf(task.stage)}`;
      const msg = summarize(task.message || '等待 Agent 事件…', BUBBLE_MSG_MAX);

      if (node.name !== name) {
        node.nameEl.textContent = name;
        node.name = name;
      }
      if (node.meta !== meta) {
        node.metaEl.textContent = meta;
        node.meta = meta;
      }
      if (node.msg !== msg) {
        node.msgEl.textContent = msg;
        node.msg = msg;
      }
      if (node.color !== task.color) {
        node.nameEl.style.color = placement.back && !hot ? '#64748b' : task.color;
        node.dotEl.style.background = task.color;
        node.dotEl.style.boxShadow = `0 0 5px ${task.color}`;
        node.color = task.color;
      }
    }
  };

  // ===== 12. 主循环 =====
  const tick = (now: number): void => {
    rafId = window.requestAnimationFrame(tick);
    const delta = lastTs === 0 ? 0.016 : Math.min(0.12, (now - lastTs) / 1000);
    lastTs = now;

    const isPaused = pausedRef.current;
    if (isPaused && !dirty) return; // 保留最后一帧，不黑屏、不耗电
    dirty = false;
    const dt = isPaused ? 0 : delta;
    elapsed += dt;

    // 自转
    if (dt > 0) {
      globeGroup.rotation.y += dt * SPIN_SPEED;
      stars.rotation.y += dt * 0.004;
      dust.rotation.y -= dt * 0.02;
      arcGroup.rotation.y -= dt * 0.06;
    }

    // 光呼吸（幅度收小：v1 的 0.85~1.15 在低阈值 Bloom 下会一明一暗地闪）
    const breathe = 0.94 + Math.sin(elapsed * 1.4) * 0.06;
    glowMaterial.uniforms['uIntensity'].value = breathe;
    coreLight.intensity = 9 + Math.sin(elapsed * 1.4) * 2.5;

    // 节点脉冲 / 活跃光晕缩放
    for (const ring of rings) {
      for (const node of ring.nodes) {
        if (node.pulse) {
          node.pulseT += dt;
          const phase = (node.pulseT % 1.6) / 1.6;
          const scale = 1 + phase * 1.45;
          node.pulse.scale.set(scale, scale, 1);
          const pulseMaterial = node.pulse.material;
          if (pulseMaterial instanceof THREE.MeshBasicMaterial) {
            pulseMaterial.opacity = 0.7 * (1 - phase);
          }
          node.pulse.lookAt(camera.position);
        }
        if (node.sprite && node.active && node.spriteBase > 0) {
          // v1 这里直接把 scale 覆盖成 1.05（基准是 0.42），光晕瞬间放大 2.5 倍——
          // 叠加低阈值 Bloom 后就是截图里那一大团白斑。必须按基准缩放。
          const k = 1 + Math.sin(elapsed * 2.2) * 0.08;
          node.sprite.scale.set(node.spriteBase * k, node.spriteBase * k, 1);
        }
      }
    }

    // 相机轻微浮动
    if (dt > 0) {
      camera.position.x = Math.sin(elapsed * 0.16) * 0.5;
      camera.position.y = CAM_BASE_Y + Math.sin(elapsed * 0.22) * 0.24;
      camera.lookAt(0, 0, 0);
    }

    try {
      composer.render();
    } catch (error) {
      // 着色器编译失败 / context lost 等 → 停循环并上报，交给 Auto 回落 Canvas 2D
      stopLoop();
      fail(error);
      return;
    }
    updateBubbles();
  };

  const startLoop = (): void => {
    if (rafId !== 0) return;
    lastTs = 0;
    dirty = true;
    rafId = window.requestAnimationFrame(tick);
  };

  const stopLoop = (): void => {
    if (rafId === 0) return;
    window.cancelAnimationFrame(rafId);
    rafId = 0;
  };

  // 页面隐藏时彻底停掉 rAF（省电；浏览器也会把 rAF 降频，但停掉更彻底）
  const handleVisibility = (): void => {
    if (document.hidden) {
      stopLoop();
    } else {
      startLoop();
    }
  };
  document.addEventListener('visibilitychange', handleVisibility);

  // WebGL 上下文丢失（显存耗尽 / GPU 进程崩溃 / 驱动重置）→ 回落 Canvas 2D
  const handleContextLost = (event: Event): void => {
    event.preventDefault();
    fail(new Error('WebGL context lost'));
  };
  canvas.addEventListener('webglcontextlost', handleContextLost);

  // ===== 13. 首帧 =====
  buildTasks(tasksRef.current);
  startLoop();

  // ===== 14. teardown：释放全部 GPU 资源与监听器（幂等）=====
  let torndown = false;
  return (): void => {
    if (torndown) return;
    torndown = true;

    stopLoop();
    document.removeEventListener('visibilitychange', handleVisibility);
    canvas.removeEventListener('webglcontextlost', handleContextLost);
    resizeObserver.disconnect();

    pickRef.current = null;
    syncRef.current = null;
    wakeRef.current = null;

    // 气泡 DOM（每个任务一个，由 rAF 循环按需创建）
    bubbles.forEach((node) => node.el.remove());
    bubbles.clear();

    // 场景图里的 geometry / material / texture
    disposeSubtree(scene);
    rings = [];
    pickables = [];

    // 后处理链（内部 RenderTarget 贴图）
    bloomPass.dispose();
    outputPass.dispose();
    composer.dispose();

    // 渲染器与 WebGL 上下文
    renderer.dispose();
    renderer.forceContextLoss();

    if (canvas.parentNode === wrap) wrap.removeChild(canvas);
  };
}

// ---------- 组件 ----------

/**
 * 气泡层样式：铺满星球容器、不吃鼠标事件。
 *
 * 具体的气泡节点由 rAF 循环按「当前可见任务」动态创建（每个任务一个），
 * 这样不需要 React 为 5 个气泡各维护一棵受控子树，也不必每帧 setState。
 */
const BUBBLE_LAYER_STYLE: CSSProperties = {
  position: 'absolute',
  inset: 0,
  zIndex: 3,
  pointerEvents: 'none',
  overflow: 'hidden',
};

/**
 * 大屏星球（three.js / WebGL 版）。
 *
 * 与 Canvas 2D 版接口一致；动画完全跑在 rAF 闭包里，不触发任何 React 渲染
 * （`hover` 的 cursor 切换是唯一例外，且只在状态变化时才 setState）。
 */
export default function PlanetSphereGL({
  tasks,
  paused,
  onTogglePause,
  onSelectTask,
  onHoverTask,
}: Props) {
  const wrapRef = useRef<HTMLDivElement>(null);
  const bubbleLayerRef = useRef<HTMLDivElement>(null);

  const pausedRef = useRef<boolean>(paused);
  const tasksRef = useRef<PlanetTask[]>(tasks);
  const selectRef = useRef<((taskId: string) => void) | undefined>(onSelectTask);
  const syncRef = useRef<((next: PlanetTask[]) => void) | null>(null);
  const pickRef = useRef<((clientX: number, clientY: number) => string | null) | null>(null);
  const wakeRef = useRef<(() => void) | null>(null);
  /** 当前悬停的任务（渲染循环读它做气泡高亮）。 */
  const hoverRef = useRef<string | null>(null);
  /** 悬停回调放 ref：换回调不应该重建整个 WebGL 场景。 */
  const hoverCbRef = useRef<((taskId: string | null) => void) | undefined>(onHoverTask);

  const [fatal, setFatal] = useState<Error | null>(null);
  const [hovering, setHovering] = useState<boolean>(false);

  // props → refs（循环里读到最新值，但不重启循环）
  useEffect(() => {
    pausedRef.current = paused;
  }, [paused]);

  useEffect(() => {
    selectRef.current = onSelectTask;
  }, [onSelectTask]);

  useEffect(() => {
    hoverCbRef.current = onHoverTask;
  }, [onHoverTask]);

  useEffect(() => {
    tasksRef.current = tasks;
    syncRef.current?.(tasks);
  }, [tasks]);

  // 主 effect：只在挂载时建场景，卸载时释放
  useEffect(() => {
    const wrap = wrapRef.current;
    const layer = bubbleLayerRef.current;
    if (!wrap || !layer) return undefined;

    let disposed = false;
    const fail = (error: unknown): void => {
      if (disposed) return;
      // 抛给 PlanetSphereAuto 的 ErrorBoundary → 回落 Canvas 2D 版
      setFatal(error instanceof Error ? error : new Error(String(error)));
    };

    let teardown: (() => void) | null = null;
    try {
      teardown = createStage({
        wrap,
        bubbleLayer: layer,
        pausedRef,
        tasksRef,
        hoverRef,
        wakeRef,
        syncRef,
        pickRef,
        fail,
      });
    } catch (error) {
      fail(error);
      return undefined;
    }

    return () => {
      disposed = true;
      teardown?.();
    };
  }, []);

  // 致命错误：在渲染期抛出，由上层 ErrorBoundary 接管（React 推荐的降级姿势）
  if (fatal) throw fatal;

  const hoverTaskId = useCallback(
    (clientX: number, clientY: number): string | null => pickRef.current?.(clientX, clientY) ?? null,
    [],
  );

  const hiddenCount = Math.max(0, tasks.length - MAX_GL_RINGS);

  return (
    <div
      ref={wrapRef}
      style={{
        position: 'relative',
        width: '100%',
        height: '100%',
        minHeight: 300,
        overflow: 'hidden',
        // 与 renderer.setClearColor 一致的深色底：即便首帧还没画出来也不会闪白。
        background: '#03060d',
      }}
      onMouseMove={(event) => {
        const hit = hoverTaskId(event.clientX, event.clientY);
        // 注意：canvas 是 createStage 里 appendChild 进去的（不是 firstElementChild，
        // 首个子节点是气泡层 DOM），必须精确查询，否则光标永远不变。
        const canvas = wrapRef.current?.querySelector('canvas');
        if (canvas) canvas.style.cursor = hit ? 'pointer' : 'default';
        setHovering(hit !== null);
        if (hoverRef.current !== hit) {
          hoverRef.current = hit;
          // 高亮对应气泡（其它气泡变淡）；暂停态也要立刻能看到 → 唤醒一帧
          hoverCbRef.current?.(hit);
          wakeRef.current?.();
        }
      }}
      onMouseLeave={() => {
        const canvas = wrapRef.current?.querySelector('canvas');
        if (canvas) canvas.style.cursor = 'default';
        setHovering(false);
        if (hoverRef.current !== null) {
          hoverRef.current = null;
          hoverCbRef.current?.(null);
          wakeRef.current?.();
        }
      }}
      onClick={(event) => {
        const taskId = hoverTaskId(event.clientX, event.clientY);
        if (taskId) selectRef.current?.(taskId);
      }}
    >
      {/* 气泡层：DOM 覆盖层，每个任务一个气泡，由 rAF 循环按需创建并直接改 style */}
      <div ref={bubbleLayerRef} data-rsi-bubble-layer="1" style={BUBBLE_LAYER_STYLE} />

      {/* 右上角：暂停/恢复自转 */}
      <div style={{ position: 'absolute', top: 6, right: 6, display: 'flex', gap: 6, zIndex: 4 }}>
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

      {/* 待命态：无运行中任务时给一句提示（与 Canvas 2D 版的 STANDBY 对齐）。
          三维里球体依然会被绘制（实心球 + 经纬网 + 表面弧 + 星空），不会被清空。 */}
      {tasks.length === 0 && (
        <div
          style={{
            position: 'absolute',
            left: 0,
            right: 0,
            top: '50%',
            transform: 'translateY(-50%)',
            textAlign: 'center',
            pointerEvents: 'none',
            zIndex: 3,
            fontFamily: FONT_STACK,
          }}
        >
          <div style={{ fontSize: 13, fontWeight: 600, letterSpacing: 3, color: 'rgba(147,163,189,0.92)' }}>
            STANDBY
          </div>
          <div style={{ fontSize: 12, color: 'rgba(100,116,139,0.9)', marginTop: 4 }}>
            暂无运行中任务 · 平台待命
          </div>
        </div>
      )}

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
          zIndex: 4,
          fontFamily: FONT_STACK,
        }}
      >
        <LegendItem color={COLOR_DONE} label="已完成" />
        <LegendItem color={COLOR_ACTIVE} label="执行中" ring />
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
            zIndex: 4,
          }}
        >
          球体仅承载最近 {MAX_GL_RINGS} 个任务 · 另有 {hiddenCount} 个见下方进度列表
        </div>
      )}

      {/* WebGL 渲染中：鼠标可点提示（hover 时显示） */}
      {hovering && (
        <div
          style={{
            position: 'absolute',
            left: 10,
            top: 8,
            fontSize: 10,
            letterSpacing: 1,
            color: '#38bdf8',
            opacity: 0.75,
            pointerEvents: 'none',
            zIndex: 4,
          }}
        >
          CLICK NODE → 打开任务详情
        </div>
      )}
    </div>
  );
}

/** 图例圆点（与 Canvas 版保持一致的视觉）。 */
function LegendItem({ color, label, ring = false }: { color: string; label: string; ring?: boolean }) {
  return (
    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
      <span
        style={{
          width: 8,
          height: 8,
          borderRadius: '50%',
          background: ring ? 'transparent' : color,
          border: ring ? `1.5px solid ${color}` : `1px solid rgba(255,255,255,0.18)`,
          boxShadow: ring ? `0 0 6px ${color}` : `0 0 5px ${color}`,
        }}
      />
      {label}
    </span>
  );
}
