/**
 * ECharts 按需注册（全仓唯一的 echarts 入口）。
 *
 * 为什么不用 `import * as echarts from 'echarts'`：
 *   全量包会打进 ~1MB（raw）的图表代码，而本项目实际只用了 3 种图 + 4 个组件。
 *   改成 `echarts/core` + 显式 `echarts.use([...])` 后，只有真正用到的模块进入产物。
 *
 * 使用约定：
 *   - 业务代码 **禁止** 直接从 'echarts' 引入运行时（只允许从本模块引入）；
 *   - 新增图表类型时，必须在 `CHART_MODULES` / `COMPONENT_MODULES` 中登记，
 *     否则运行时会静默不渲染（ECharts 的经典坑）。
 *
 * 已登记清单（grep 全仓得出，勿凭感觉增减）：
 *   图表：LineChart（进化曲线）、BarChart（单目标候选对比）、ScatterChart（多目标 Pareto 散点）
 *   组件：GridComponent（直角坐标系）、TooltipComponent（悬浮提示）、
 *         LegendComponent（图例）、MarkLineComponent（基线参考线）
 *   渲染器：CanvasRenderer
 *   未使用：Pie / Gauge / Radar / Geo / DataZoom / Title / Toolbox / VisualMap / Dataset
 */

import * as echarts from 'echarts/core';
import { BarChart, LineChart, ScatterChart } from 'echarts/charts';
import type {
  BarSeriesOption,
  LineSeriesOption,
  ScatterSeriesOption,
} from 'echarts/charts';
import {
  GridComponent,
  LegendComponent,
  MarkLineComponent,
  TooltipComponent,
} from 'echarts/components';
import type {
  GridComponentOption,
  LegendComponentOption,
  TooltipComponentOption,
} from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import type { ComposeOption } from 'echarts/core';

/** 图表类型模块（新增图表在此登记）。 */
const CHART_MODULES = [LineChart, BarChart, ScatterChart];

/** 组件模块（新增组件在此登记）。 */
const COMPONENT_MODULES = [
  GridComponent,
  TooltipComponent,
  LegendComponent,
  MarkLineComponent,
];

// 只注册一次（模块级副作用，HMR 重复执行也是幂等的）。
echarts.use([...CHART_MODULES, ...COMPONENT_MODULES, CanvasRenderer]);

/**
 * 与已注册模块严格对齐的 option 类型。
 *
 * 用 ComposeOption 而不是全量 `EChartsOption`，好处是写错/用了未注册的图表类型时
 * 在编译期就能报错（例如写 `type: 'pie'` 会直接 TS 报错）。
 */
export type EChartsOption = ComposeOption<
  | LineSeriesOption
  | BarSeriesOption
  | ScatterSeriesOption
  | GridComponentOption
  | TooltipComponentOption
  | LegendComponentOption
>;

/** 图表实例类型（供 onReady 回调等场景使用）。 */
export type EChartsInstance = echarts.ECharts;

export type { BarSeriesOption, LineSeriesOption, ScatterSeriesOption };

export { echarts };
export default echarts;
