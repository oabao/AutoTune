import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
// RSI 前端构建配置。
// - dev：Vite dev server 启动于 5173，将 /api 代理到 Go 后端 (8088)。
// - build：产物输出到 dist/，由 Go Gin 静态托管。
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
    },
});
