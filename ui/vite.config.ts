/// <reference types="vitest/config" />
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const rootDir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const docsDir = path.resolve(rootDir, 'docs')
const srcDir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), 'src')

// SIMPLEBASE_DEV_API_PROXY 由 ./build.sh dev 注入，默认本机 8080
const apiTarget = process.env.SIMPLEBASE_DEV_API_PROXY || 'http://127.0.0.1:8080'

export default defineConfig({
  plugins: [vue(), tailwindcss()],
  resolve: {
    alias: {
      '@docs': docsDir,
      '@': srcDir
    }
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test/setup.ts'],
    css: false,
    coverage: {
      provider: 'v8',
      reporter: ['text', 'text-summary', 'json-summary'],
      reportsDirectory: './coverage',
      include: ['src/**/*.{ts,js,vue}'],
      exclude: [
        'src/components/ui/**',
        'src/**/*.d.ts',
        'src/test/**',
        'src/main.ts',
        'src/services/types.ts'
      ],
      thresholds: {
        statements: 90,
        lines: 90,
        functions: 90,
        branches: 90
      }
    }
  },
  server: {
    port: 5173,
    fs: {
      // repo-root docs/ lives outside Vite root (ui/)
      allow: [rootDir, docsDir]
    },
    proxy: {
      '/v1': { target: apiTarget, changeOrigin: true },
      '/health': { target: apiTarget, changeOrigin: true },
      // 云函数调用面前缀（ui-gofunction-plan §7.2）：UI 自身不请求此前缀，
      // 仅供 GoFuncTestModal 展示的 invokeUrl 在 dev 模式下手动 curl 时转发
      // 以 ^ 锚定带斜杠的前缀：裸 '/go' 会按前缀匹配吞掉前端路由 /gofunctions。
      '^/go/': { target: apiTarget, changeOrigin: true },
      // 云沙盒 E2B 兼容 API（控制面 /e2b/**、envd /e2b/envd/**、扩展 /e2b/ext/**）。
      // 终端 WebSocket 后端会校验 Origin 与 Host 同源，所以保留原 Host（changeOrigin: false）并开启 ws。
      '/e2b': { target: apiTarget, changeOrigin: false, ws: true }
    }
  },
  preview: {
    fs: {
      allow: [rootDir, docsDir]
    }
  }
})
