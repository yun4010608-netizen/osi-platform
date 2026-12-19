/* eslint-disable react-refresh/only-export-components */
import { useState, useEffect, useCallback, useRef } from 'react'
import { ChevronDown, GitBranch, Lock, Play, Trash2, Unlock } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { SectionTabs } from '@/components/osi/SectionTabs'
import { NewRunDialog } from '@/components/workspace/NewRunDialog'
import { ForceUnlockDialog } from '@/components/workspace/ForceUnlockDialog'
import { DestroyRunDialog } from '@/components/workspace/DestroyRunDialog'
import { lockApi, type LockInfo } from '@/services/lock-api'
import { stateApi } from '@/services/state-api'
import { useToast } from '@/hooks/use-toast'
import { workspaceSource } from '@/lib/workspace-display'
import type { Workspace, WorkspaceTab } from '@/types'
import { useOsiAuth } from '@/contexts/OsiAuthContext'

/** 워크스페이스 탭 (디자인: 개요 · Runs · State · 변수 · 설정) */
export const WORKSPACE_TABS: { key: WorkspaceTab; label: string }[] = [
  { key: 'overview', label: '개요' },
  { key: 'runs', label: 'Runs' },
  { key: 'states', label: 'State' },
  { key: 'variables', label: '변수' },
  { key: 'settings', label: '설정' },
]

interface WorkspaceHeaderProps {
  workspace: Workspace
  currentTab: WorkspaceTab
  onRunCreated?: () => void
}

/** 워크스페이스 머리: 이름 · 잠금 · 저장소 정보 · Plan 실행 · 탭 */
export function WorkspaceHeader({ workspace, currentTab, onRunCreated }: WorkspaceHeaderProps) {
  const [dialogOpen, setDialogOpen] = useState(false)
  const [destroyOpen, setDestroyOpen] = useState(false)
  const [stateEmpty, setStateEmpty] = useState(true)
  const [stateError, setStateError] = useState(false)
  const [resourceCount, setResourceCount] = useState<number | null>(null)
  const [locked, setLocked] = useState(false)
  const [lockInfo, setLockInfo] = useState<LockInfo | null>(null)
  const [unlocking, setUnlocking] = useState(false)
  const [unlockOpen, setUnlockOpen] = useState(false)
  // 승인 대기 중에는 승인이 이 화면의 주 행동이라 Run 실행을 보조 버튼으로 둔다
  const awaitingApproval = workspace.current_status === 'needs_confirmation'
  const { toast } = useToast()
  const { hasPermission } = useOsiAuth()
  // 서버와 같은 기준: Run 은 operator 이상, 강제 해제는 관리자 (viewer 에게 눌리는 버튼을 보이지 않게)
  const canRun = hasPermission('run:create')
  const canForceUnlock = hasPermission('lock:force_unlock')
  const pollRef = useRef<ReturnType<typeof setInterval> | null>(null)

  const checkLock = useCallback(async () => {
    try {
      const { data } = await lockApi.getStatus(workspace.id)
      setLocked(data.locked)
      setLockInfo(data.locked ? (data.lock_info ?? null) : null)
    } catch {
      setLocked(false)
      setLockInfo(null)
    }
  }, [workspace.id])

  // 마운트 시 즉시 체크 + 10초 폴링
  useEffect(() => {
    checkLock()
    pollRef.current = setInterval(checkLock, 10_000)
    return () => { if (pollRef.current) clearInterval(pollRef.current) }
  }, [checkLock])

  // State 가 비어 있으면 Destroy 를 막는다
  useEffect(() => {
    stateApi.listResources(workspace.id)
      .then(({ data }) => {
        setStateEmpty(data.resource_count === 0)
        setResourceCount(data.resource_count)
        setStateError(false)
      })
      .catch(() => { setStateEmpty(true); setStateError(true) })
  }, [workspace.id])

  const handleForceUnlock = async () => {
    setUnlocking(true)
    try {
      await lockApi.forceUnlock(workspace.id)
      toast({ title: '잠금이 해제되었습니다.' })
      setLocked(false)
      setLockInfo(null)
    } catch {
      toast({ variant: 'destructive', title: '잠금 해제 실패' })
    } finally {
      setUnlockOpen(false)
      setUnlocking(false)
    }
  }

  const destroyHint = stateError
    ? '상태를 불러오지 못해 Destroy를 사용할 수 없습니다. 잠시 후 다시 시도하세요.'
    : stateEmpty
      ? 'Destroy할 리소스가 없습니다 (상태가 비어 있음).'
      : undefined
  const source = workspaceSource(workspace)

  return (
    <section className="-mx-4 -mt-7 flex flex-col gap-4 border-b bg-card px-4 pt-[22px] md:-mx-8 md:px-8">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex min-w-0 flex-col gap-1.5">
          <div className="flex flex-wrap items-center gap-2.5">
            <h1 className="text-[26px] font-semibold leading-tight tracking-[-0.02em]">{workspace.name}</h1>
            {locked && (
              <span className="inline-flex h-6 items-center gap-1.5 rounded-badge bg-warning-bg px-2 text-xs font-semibold text-warning">
                <Lock className="h-3 w-3" strokeWidth={2.2} />
                잠김
                {lockInfo?.run_id ? ` · ${lockInfo.run_id}` : lockInfo?.operation ? ` · ${lockInfo.operation}` : ''}
                {lockInfo?.locked_by ? ` · ${lockInfo.locked_by}` : ''}
              </span>
            )}
          </div>
          {workspace.description && <p className="text-ink-2 dark:text-muted-foreground">{workspace.description}</p>}
          <div className="flex flex-wrap items-center gap-x-[18px] gap-y-1.5 text-[13px] text-muted-foreground">
            {source && (
              <span className="inline-flex items-center gap-1.5 font-mono text-[12.5px]">
                <GitBranch className="h-3.5 w-3.5" strokeWidth={1.8} />
                {source}
              </span>
            )}
            {workspace.opentofu_version && (
              <span className="font-mono text-[12.5px]">OpenTofu {workspace.opentofu_version}</span>
            )}
            {resourceCount !== null && !stateError && <span>리소스 {resourceCount}</span>}
            {workspace.tags && workspace.tags.length > 0 && <span>{workspace.tags.join(' · ')}</span>}
          </div>
        </div>

        <div className="flex flex-wrap gap-2">
          {locked && canForceUnlock && (
            <Button variant="dangerOutline" onClick={() => setUnlockOpen(true)} disabled={unlocking}>
              <Unlock className="h-[15px] w-[15px]" strokeWidth={1.8} />
              {unlocking ? '해제 중...' : '강제 잠금 해제'}
            </Button>
          )}
          <div className="inline-flex">
            <Button
              variant={awaitingApproval ? 'outline' : 'default'}
              className="rounded-r-none"
              onClick={() => setDialogOpen(true)}
              disabled={!canRun}
              title={canRun ? undefined : 'Run 을 실행할 권한이 없습니다 (operator 이상)'}
            >
              <Play className="h-3.5 w-3.5 fill-current" />
              Run 실행
            </Button>
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  size="icon"
                  variant={awaitingApproval ? 'outline' : 'default'}
                  className="rounded-l-none border-l border-ink-2"
                  aria-label="다른 Run 유형: Destroy Plan"
                  disabled={!canRun}
                >
                  <ChevronDown className="h-4 w-4" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem
                  disabled={stateEmpty}
                  title={destroyHint}
                  onSelect={() => setDestroyOpen(true)}
                  className="text-danger focus:text-danger"
                >
                  <Trash2 className="mr-2 h-4 w-4" />
                  Destroy Plan
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </div>
      </div>

      <SectionTabs
        label="워크스페이스 탭"
        current={currentTab}
        className="-mb-px border-b-0"
        tabs={WORKSPACE_TABS.map((tab) => ({
          key: tab.key,
          label: tab.label,
          to: `/workspaces/${workspace.id}?tab=${tab.key}`,
        }))}
      />

      <ForceUnlockDialog
        open={unlockOpen}
        onOpenChange={setUnlockOpen}
        workspaceName={workspace.name}
        lock={lockInfo}
        busy={unlocking}
        onConfirm={handleForceUnlock}
      />
      <NewRunDialog
        workspaceId={workspace.id}
        workspaceName={workspace.name}
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        onRunCreated={onRunCreated}
      />
      <DestroyRunDialog
        workspaceId={workspace.id}
        workspaceName={workspace.name}
        open={destroyOpen}
        onOpenChange={setDestroyOpen}
        onRunCreated={onRunCreated}
      />
    </section>
  )
}
