import { useEffect, useState } from 'react'
import api from '@/services/api'

/** gateway /health/detailed 의 서비스 이름 → 화면 이름 */
export const HEALTH_LABELS: Record<string, string> = {
  'workspace-service': '워크스페이스',
  'execution-engine': '실행 엔진',
  'state-manager': 'State · S3',
  'lock-manager': '잠금 · DynamoDB',
  'secret-manager': '시크릿',
  'auth-service': '인증',
}

export interface PlatformHealth {
  /** 서비스별 정상 여부 (gateway 가 응답했으면 API 는 정상) */
  services: { key: string; label: string; ok: boolean }[]
  allOk: boolean
  checkedAt: Date
}

/** /api 기준 주소에서 gateway 루트의 /health/detailed 주소를 만든다 */
function healthUrl(): string {
  const base = api.defaults.baseURL || '/api'
  const absolute = new URL(base.endsWith('/') ? base : `${base}/`, window.location.href)
  return new URL('../health/detailed', absolute).toString()
}

/**
 * 플랫폼 상태 (30초마다). 실제 응답만 보여 준다. 받지 못하면 null.
 */
export function usePlatformHealth(intervalMs = 30_000): PlatformHealth | null {
  const [health, setHealth] = useState<PlatformHealth | null>(null)

  useEffect(() => {
    let cancelled = false
    const load = async () => {
      try {
        const { data } = await api.get<{ services?: Record<string, { status: string }> }>(healthUrl())
        if (cancelled) return
        const entries = Object.entries(data.services ?? {})
        const services = [
          { key: 'api', label: 'API', ok: true },
          ...entries.map(([key, value]) => ({
            key,
            label: HEALTH_LABELS[key] ?? key,
            ok: value.status === 'ok',
          })),
        ]
        setHealth({ services, allOk: services.every((s) => s.ok), checkedAt: new Date() })
      } catch {
        if (!cancelled) setHealth(null)
      }
    }
    load()
    const timer = setInterval(load, intervalMs)
    return () => {
      cancelled = true
      clearInterval(timer)
    }
  }, [intervalMs])

  return health
}
