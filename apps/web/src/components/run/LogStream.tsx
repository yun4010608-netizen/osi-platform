import { useEffect, useRef, useState } from 'react'
import { Loader2 } from 'lucide-react'
import { cn } from '@/lib/utils'
import { runApi } from '@/services/run-api'
import { tokenManager } from '@/services/token-manager'

interface LogStreamProps {
  runId: string
  status: string
  phase?: 'plan' | 'apply'
  /** 높이 제한을 푼다 (크게 보기) */
  expanded?: boolean
}

const API_BASE = import.meta.env.VITE_API_BASE_URL || '/api'

/** 로그 한 줄의 색 (CLI 출력 모양을 따른다). 장식일 뿐이라 글자는 그대로 둔다. */
function lineClass(line: string): string | undefined {
  const t = line.trimStart()
  // Plan 의 변경 줄(+ ~ − ±)은 들여쓰기돼 있다. 맨 앞의 "- Installing …" 같은 init 진행 줄은 오류가 아니라 칠하지 않는다
  const diff = t !== line
  if (t.startsWith('$ ')) return 'text-signal'
  if (/^(Error|│ Error)/.test(t)) return 'text-[#F2A097]'
  if (diff && (t.startsWith('-/+') || t.startsWith('+/-') || t.startsWith('- '))) return 'text-[#F2A097]'
  if (diff && t.startsWith('+ ')) return 'text-[#7CD992]'
  if (diff && t.startsWith('~ ')) return 'text-[#F2C27A]'
  if (t.startsWith('#')) return 'text-rail-dim'
  if (/successfully|Apply complete!|No changes\./i.test(t)) return 'text-[#7CD992]'
  if (/^Warning/.test(t)) return 'text-[#F2C27A]'
  return undefined
}

interface LogTextProps {
  text: string
  expanded?: boolean
  live?: boolean
  emptyText?: string
}

/** 어두운 로그 본문 (실행 로그 패널 안). */
export function LogText({ text, expanded, live, emptyText = '로그가 없습니다.' }: LogTextProps) {
  const boxRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    // 실시간 로그는 상자 안에서만 맨 아래로 내린다 (화면 전체는 움직이지 않는다)
    if (live && boxRef.current) boxRef.current.scrollTop = boxRef.current.scrollHeight
  }, [text, live])

  return (
    <div
      ref={boxRef}
      className={cn('overflow-auto px-[18px] pb-5 pt-4', expanded ? 'max-h-none' : 'max-h-[600px]')}
      style={{ scrollbarWidth: 'thin', scrollbarColor: '#2A313C #0B0E12' }}
    >
      <pre className="whitespace-pre-wrap break-words font-mono text-[12.5px] leading-[1.75]">
        {text.trim().length === 0
          ? emptyText
          : text.split('\n').map((line, i) => (
              <span key={i} className={lineClass(line)}>
                {line}
                {'\n'}
              </span>
            ))}
      </pre>
    </div>
  )
}

/** SSE 스트리밍으로 로그를 받는다. 끝난 Run 은 REST 로 한 번에 가져온다. */
export function LogStream({ runId, status, phase, expanded }: LogStreamProps) {
  const [logs, setLogs] = useState<string>('')
  const [loading, setLoading] = useState(true)
  const [streaming, setStreaming] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const abortRef = useRef<AbortController | null>(null)
  // SSE로 로그를 한 번이라도 받았으면 true — 이후 REST로 덮어쓰지 않음
  const sseReceivedRef = useRef(false)

  useEffect(() => {
    abortRef.current?.abort()
    const controller = new AbortController()
    abortRef.current = controller
    sseReceivedRef.current = false

    const isActive = status === 'running' || status === 'queued' || status === 'applying'

    async function startStream() {
      try {
        const token = tokenManager.getAccessToken()
        const phaseParam = phase ? `?phase=${phase}` : ''
        const resp = await fetch(
          `${API_BASE}/v1/runs/${runId}/logs/stream${phaseParam}`,
          {
            headers: {
              Authorization: token ? `Bearer ${token}` : '',
              Accept: 'text/event-stream',
            },
            signal: controller.signal,
          },
        )

        if (!resp.ok || !resp.body) {
          await fetchLogsRest()
          return
        }

        setLoading(false)
        setStreaming(true)
        setLogs('')

        const reader = resp.body.getReader()
        const decoder = new TextDecoder()
        let buffer = ''

        while (true) {
          let readResult
          try {
            readResult = await reader.read()
          } catch {
            // 서버가 스트림을 닫으면 (ERR_INCOMPLETE_CHUNKED_ENCODING 등) 정상 종료 처리
            break
          }
          const { done, value } = readResult
          if (done) break

          buffer += decoder.decode(value, { stream: true })
          const lines = buffer.split('\n')
          buffer = lines.pop() || ''

          for (const line of lines) {
            if (line.startsWith('data: ')) {
              const data = line.slice(6)
              if (data === 'stream_end') {
                setStreaming(false)
                sseReceivedRef.current = true
                return
              }
              sseReceivedRef.current = true
              setLogs((prev) => prev + data + '\n')
            }
          }
        }
        setStreaming(false)
      } catch (e: unknown) {
        if ((e as Error).name === 'AbortError') return
        // SSE로 이미 로그를 받았으면 스트림 종료 에러 무시
        if (sseReceivedRef.current) {
          setStreaming(false)
          return
        }
        await fetchLogsRest()
      }
    }

    async function fetchLogsRest() {
      // SSE로 이미 로그를 받았으면 REST로 덮어쓰지 않음
      if (sseReceivedRef.current) {
        setLoading(false)
        return
      }
      try {
        const { data } = await runApi.getLogs(runId)
        const logText = data.logs ?? [data.stdout, data.stderr].filter(Boolean).join('\n')
        setLogs(logText)
        setError(null)
      } catch (e: unknown) {
        const err = e as { response?: { data?: { detail?: string } } }
        setError(err.response?.data?.detail || '로그를 불러올 수 없습니다.')
      } finally {
        setLoading(false)
      }
    }

    // 완료된 run은 REST로 바로 가져옴 (SSE 불필요)
    if (!isActive) {
      fetchLogsRest()
    } else {
      startStream()
    }
    return () => controller.abort()
  }, [runId, status, phase])

  const isActive = status === 'running' || status === 'queued' || status === 'applying'
  const live = isActive || streaming

  // 끝난 Run 을 불러오는 동안만 자리표시. 활성 Run 은 아래 '준비 중' 문구로 처리해
  // 자리표시↔빈 상자 깜박임을 막는다.
  if (loading && !isActive) {
    return <p className="px-[18px] py-4 font-mono text-[12.5px] text-rail-dim">로그를 불러오는 중…</p>
  }

  if (error) {
    return <p className="px-[18px] py-4 text-[13px] text-[#F2A097]">{error}</p>
  }

  if (isActive && logs.trim().length === 0) {
    return (
      <p className="flex items-center gap-2 px-[18px] py-4 text-xs text-rail-dim">
        <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
        실행 환경을 준비하고 있습니다 (파드 생성·스케줄링 중)... 로그가 준비되면 표시됩니다.
      </p>
    )
  }

  return (
    <div className="relative">
      {live && (
        <span className="absolute right-4 top-3 inline-flex items-center gap-1.5 text-xs text-rail-dim">
          <span className="h-2 w-2 animate-pulse rounded-full bg-signal" aria-hidden="true" />
          실시간
        </span>
      )}
      <LogText text={logs} expanded={expanded} live={live} />
    </div>
  )
}
