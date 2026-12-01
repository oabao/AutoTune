import type { ThemeConfig } from 'antd';

/**
 * RSI 平台深色工程主题。
 * 参考 docs/ui/demo 的工程驾驶舱视觉语言（深色底 + 高对比卡片 + 状态色）。
 */
export const rsiTheme: ThemeConfig = {
  token: {
    colorPrimary: '#3b82f6',
    colorInfo: '#3b82f6',
    colorSuccess: '#22c55e',
    colorWarning: '#f59e0b',
    colorError: '#ef4444',
    colorBgBase: '#0b0f1a',
    colorBgContainer: '#121a2b',
    colorBgElevated: '#182238',
    colorBgLayout: '#0b0f1a',
    colorBorder: '#22304d',
    colorBorderSecondary: '#1a2540',
    colorTextBase: '#e6edf7',
    colorText: '#e6edf7',
    colorTextSecondary: '#93a3bd',
    colorTextTertiary: '#64748b',
    borderRadius: 8,
    fontFamily:
      "-apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Microsoft YaHei', 'Helvetica Neue', Arial, sans-serif",
    fontSize: 13,
  },
  components: {
    Layout: {
      siderBg: '#0d1220',
      headerBg: '#0d1220',
      bodyBg: '#0b0f1a',
    },
    Menu: {
      darkItemBg: '#0d1220',
      darkSubMenuItemBg: '#0a0e18',
      darkItemSelectedBg: '#1a2740',
      darkItemHoverBg: '#16203a',
    },
    Card: {
      colorBgContainer: '#121a2b',
    },
    Table: {
      colorBgContainer: '#121a2b',
      headerBg: '#182238',
      rowHoverBg: '#16203a',
    },
  },
};

/** 图表统一配色（ECharts 用）。 */
export const chartColors = {
  primary: '#3b82f6',
  teal: '#2dd4bf',
  orange: '#f59e0b',
  red: '#ef4444',
  green: '#22c55e',
  purple: '#a78bfa',
  cyan: '#22d3ee',
  gray: '#64748b',
  axis: '#93a3bd',
  splitLine: '#1a2540',
};

/** 任务/候选/实验状态 → 颜色映射。 */
export const statusColorMap: Record<string, string> = {
  RUNNING: '#3b82f6',
  CREATED: '#93a3bd',
  DISCOVERING: '#22d3ee',
  BASELINING: '#22d3ee',
  ANALYZING: '#a78bfa',
  PLANNING: '#a78bfa',
  OPTIMIZING: '#3b82f6',
  EXPERIMENTING: '#3b82f6',
  EVALUATING: '#2dd4bf',
  ITERATING: '#2dd4bf',
  COMPLETED: '#22c55e',
  FAILED: '#ef4444',
  CANCELLED: '#64748b',
  PAUSED: '#f59e0b',
  WAITING_APPROVAL: '#f59e0b',
  BUDGET_EXCEEDED: '#f59e0b',
  ENVIRONMENT_UNSTABLE: '#ef4444',
  GENERATED: '#93a3bd',
  BUILDING: '#22d3ee',
  TESTING: '#22d3ee',
  BENCHMARKING: '#3b82f6',
  EVALUATED: '#2dd4bf',
  APPROVED: '#22c55e',
  ACCEPTED: '#22c55e',
  REJECTED: '#ef4444',
  PARETO_OPTIMAL: '#22c55e',
  VALID: '#2dd4bf',
  DOMINATED: '#64748b',
  INVALID: '#ef4444',
};
