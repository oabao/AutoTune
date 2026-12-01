import { useEffect, useRef } from 'react';
import { echarts, type EChartsInstance, type EChartsOption } from './echartsSetup';

interface Props {
  option: EChartsOption;
  height?: number | string;
  onReady?: (instance: EChartsInstance) => void;
}

/**
 * 轻量 ECharts 封装：深色主题 + 自动 resize + 实例回收。
 *
 * 注意：这里从 `./echartsSetup` 引入，而不是 `echarts` 全量包。
 * 全量包会让每个用到图表的页面都背上 ~1MB 的运行时，按需注册后只保留用到的图表类型。
 */
export default function EChart({ option, height = 280, onReady }: Props) {
  const ref = useRef<HTMLDivElement>(null);
  const chartRef = useRef<EChartsInstance | null>(null);

  useEffect(() => {
    if (!ref.current) return;
    const chart = echarts.init(ref.current, undefined, { renderer: 'canvas' });
    chartRef.current = chart;
    onReady?.(chart);

    const observer = new ResizeObserver(() => chart.resize());
    observer.observe(ref.current);

    return () => {
      observer.disconnect();
      chart.dispose();
      chartRef.current = null;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    chartRef.current?.setOption(option, true);
  }, [option]);

  return <div ref={ref} style={{ width: '100%', height }} />;
}
