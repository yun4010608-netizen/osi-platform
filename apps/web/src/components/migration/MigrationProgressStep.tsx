import { useState, useEffect, useCallback, useRef } from 'react'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { MigrationStep } from './MigrationStep'
import { migrationApi } from '@/services/migration-api'
import type { JobStatusResponse, JobReportResponse } from '@/types/migration'

interface MigrationProgressStepProps {
  jobId: string
}

const STATUS_LABELS: Record<string, string> = {
  pending: '대기',
  in_progress: '진행 중',
  completed: '완료',
  failed: '실패',
}

const STATUS_COLORS: Record<string, string> = {
  pending: 'bg-neutral-dot',
  in_progress: 'bg-info',
  completed: 'bg-success',
  failed: 'bg-danger',
}

export function MigrationProgressStep({ jobId }: MigrationProgressStepProps) {
  const [jobStatus, setJobStatus] = useState<JobStatusResponse | null>(null)
  const [report, setReport] = useState<JobReportResponse | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const intervalRef = useRef<ReturnType<typeof setInterval> | null>(null)

  const poll = useCallback(async () => {
    try {
      const { data } = await migrationApi.getJobStatus(jobId)
      setJobStatus(data)
      setError(null)
      if (data.status === 'completed' || data.status === 'failed') {
        try {
          const { data: rpt } = await migrationApi.getJobReport(jobId)
          setReport(rpt)
        } catch {
          // report 조회 실패는 무시 — status는 이미 표시됨
        }
        // 완료/실패 시 폴링 중지
        if (intervalRef.current) {
          clearInterval(intervalRef.current)
          intervalRef.current = null
        }
      }
    } catch {
      setError('작업 상태를 불러올 수 없습니다.')
    } finally {
      setLoading(false)
    }
  }, [jobId])

  useEffect(() => {
    poll()
    intervalRef.current = setInterval(poll, 3000)
    return () => {
      if (intervalRef.current) clearInterval(intervalRef.current)
    }
  }, [poll])

  const progressPercent = jobStatus && jobStatus.total_workspaces > 0
    ? Math.round(((jobStatus.completed_workspaces + (jobStatus.failed_workspaces || 0) + (jobStatus.skipped_workspaces || 0)) / jobStatus.total_workspaces) * 100)
    : 0

  const handleRetry = () => {
    setError(null)
    setLoading(true)
    poll()
    if (!intervalRef.current) {
      intervalRef.current = setInterval(poll, 3000)
    }
  }

  const handleDownloadReport = () => {
    if (!report) return
    const blob = new Blob([JSON.stringify(report, null, 2)], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `migration-report-${jobId}.json`
    a.click()
    URL.revokeObjectURL(url)
  }

  return (
    <MigrationStep title={report ? '옮기기 결과' : '옮기는 중'} description={<>작업 ID: <span className="font-mono">{jobId}</span></>}>
      <div className="space-y-4">
        {/* 로딩 */}
        {loading && !jobStatus && (
          <p className="text-sm text-muted-foreground">작업 상태를 불러오는 중...</p>
        )}

        {/* 에러 + 재시도 */}
        {error && (
          <div className="space-y-2">
            <div className="rounded-inner border border-danger-line bg-danger-bg p-3 text-sm text-danger" role="alert">
              {error}
            </div>
            <Button variant="outline" onClick={handleRetry}>재시도</Button>
          </div>
        )}

        {/* Progress bar */}
        {jobStatus && (
          <>
            <div className="flex items-center justify-between text-sm">
              <span>진행률: {progressPercent}%</span>
              <Badge variant="outline">{STATUS_LABELS[jobStatus.status] || jobStatus.status}</Badge>
            </div>
            <div className="w-full bg-muted rounded-full h-2" role="progressbar" aria-valuenow={progressPercent} aria-valuemin={0} aria-valuemax={100}>
              <div
                className="bg-primary h-2 rounded-full transition-all"
                style={{ width: `${progressPercent}%` }}
              />
            </div>

            {/* Workspace results */}
            {jobStatus.workspace_results.length > 0 && (
              <div className="max-h-60 overflow-y-auto space-y-1">
                {jobStatus.workspace_results.map(r => (
                  <div key={r.workspace_name} className="flex items-center gap-2 text-sm p-1" data-testid={`ws-result-${r.workspace_name}`}>
                    <div className={`w-2 h-2 rounded-full shrink-0 ${STATUS_COLORS[r.status] || 'bg-neutral-dot'}`} />
                    <span className="flex-1 truncate">{r.workspace_name}</span>
                    {r.error && (
                      <span className="text-xs text-danger truncate max-w-48" title={r.error}>
                        {r.error}
                      </span>
                    )}
                    <span className="text-muted-foreground text-xs shrink-0">{STATUS_LABELS[r.status] || r.status}</span>
                  </div>
                ))}
              </div>
            )}

            {/* 진행 중 표시 */}
            {jobStatus.status === 'in_progress' && (
              <p className="text-xs text-muted-foreground animate-pulse">마이그레이션 진행 중... 3초마다 자동 갱신</p>
            )}
            {jobStatus.status === 'pending' && (
              <p className="text-xs text-muted-foreground animate-pulse">작업 대기 중...</p>
            )}
          </>
        )}

        {/* Report summary */}
        {report && (
          <>
            <div className="grid grid-cols-3 gap-4" data-testid="report-summary">
              <div className="rounded-inner bg-success-bg p-3 text-center">
                <div className="tabular text-2xl font-bold text-success">{report.successful}</div>
                <div className="text-xs text-muted-foreground">성공</div>
              </div>
              <div className="rounded-inner bg-danger-bg p-3 text-center">
                <div className="tabular text-2xl font-bold text-danger">{report.failed}</div>
                <div className="text-xs text-muted-foreground">실패</div>
              </div>
              <div className="rounded-inner bg-neutral-bg p-3 text-center">
                <div className="tabular text-2xl font-bold text-neutral">{report.skipped}</div>
                <div className="text-xs text-muted-foreground">건너뜀</div>
              </div>
            </div>
            <div className="text-sm space-y-1 text-muted-foreground">
              <p>상태 버전: {report.total_state_versions}개 마이그레이션</p>
              <p>변수: {report.total_variables}개 마이그레이션</p>
            </div>
            <Button onClick={handleDownloadReport}>보고서 다운로드</Button>
          </>
        )}
      </div>
    </MigrationStep>
  )
}