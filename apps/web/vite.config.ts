import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import path from 'path'
import { NOTICES_FILE, renderNotices } from './scripts/third-party-notices.mjs'

/** 청크에 실제로 그린 서드파티 모듈의 라이선스 고지를 dist/THIRD-PARTY-NOTICES.txt 로 낸다 */
function thirdPartyNotices(): Plugin {
  return {
    name: 'third-party-notices',
    apply: 'build',
    generateBundle(_options, bundle) {
      const files = Object.values(bundle).flatMap((out) =>
        out.type === 'chunk' ? Object.entries(out.modules).filter(([, m]) => m.renderedLength > 0).map(([id]) => id) : [],
      )
      this.emitFile({ type: 'asset', fileName: NOTICES_FILE, source: renderNotices(files) })
    },
  }
}

// Node 22 부터 내장 localStorage 가 생겨(25 부터 기본 켜짐) jsdom 의 localStorage 를 가린다. 그 버전에서만 끈다
// (Node 20 에는 이 옵션이 없어 넣으면 테스트가 시작하지 않는다).
const nodeMajor = Number(process.versions.node.split('.')[0])
const testExecArgv = nodeMajor >= 22 ? ['--no-experimental-webstorage'] : []

export default defineConfig({
  plugins: [react(), thirdPartyNotices()],
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
    },
  },
  server: {
    port: 3000,
    proxy: {
      '/api': {
        target: 'http://localhost:8000',
        changeOrigin: true,
      },
    },
  },
  test: {
    environment: 'jsdom',
    globals: true,
    poolOptions: {
      forks: { execArgv: testExecArgv },
      threads: { execArgv: testExecArgv },
    },
  },
})
