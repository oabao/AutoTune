import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// RSI 前端构建配置。
// - dev：Vite dev server 启动于 5173，将 /api 代理到 Go 后端 (8088)。
// - build：产物输出到 dist/，由 Go Gin 静态托管。
//
// 分包策略（目标：首屏 JS 尽量小，图表/任务详情按需加载）：
//   react   —— react / react-dom / react-router-dom（框架底座，首屏必需）
//   antd    —— antd + @ant-design/icons（含 rc-* 依赖，首屏必需）
//   echarts —— 图表运行时（仅任务详情页用到，按需下载）
//   vendor  —— 其余第三方（react-query / zustand）
// 其余业务代码由路由级 React.lazy 自动切成 per-page chunk。
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:8088',
        changeOrigin: true,
      },
    },
  },
  build: {
    outDir: 'dist',
    sourcemap: false,
    // 单 chunk 告警阈值：antd + rc-* 合并后约 1MB，阈值过低只会产生噪音告警；
    // 真正的首屏体积由下面的 manualChunks + 路由懒加载控制。
    chunkSizeWarningLimit: 1200,
    rollupOptions: {
      output: {
        manualChunks: {
          // 框架底座：react 生态 + 数据/状态库（都强依赖 react，合在一起可避免
          // rollup 报 "Circular chunk: vendor -> react -> vendor"）
          react: [
            'react',
            'react-dom',
            'react/jsx-runtime',
            'react-router-dom',
            '@tanstack/react-query',
            'zustand',
          ],
          antd: ['antd', '@ant-design/icons'],
          echarts: [
            'echarts/core',
            'echarts/charts',
            'echarts/components',
            'echarts/renderers',
          ],
        },
      },
    },
  },
});
