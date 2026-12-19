import { useState, useEffect } from 'react'
import { Loader2 } from 'lucide-react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { StateResourceList } from './StateResourceList'
import { DestroyConfirmDialog } from './DestroyConfirmDialog'
import { stateApi } from '@/services/state-api'
import { useToast } from '@/hooks/use-toast'
import { getApiErrorMessage } from '@/utils/api-error'
import type { StateResource } from '@/types'

interface DestroyRunDialogProps {
  workspaceId: string
  workspaceName: string
  open: boolean
  onOpenChange: (open: boolean) => void
  onRunCreated?: () => void
}

type DestroyMode = 'all' | 'selective'

/** Destroy Run 생성 다이얼로그 */
export function DestroyRunDialog({ workspaceId, workspaceName, open, onOpenChange, onRunCreated }: DestroyRunDialogProps) {
  const { toast } = useToast()
  const [resources, setResources] = useState<StateResource[]>([])
  const [loading, setLoading] = useState(false)
  const [mode, setMode] = useState<DestroyMode>('all')
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [confirmOpen, setConfirmOpen] = useState(false)

  useEffect(() => {
    if (open) {
      setMode('all')
      setSelected(new Set())
      setConfirmOpen(false)
      loadResources()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  const loadResources = async () => {
    setLoading(true)
    try {
      const { data } = await stateApi.listResources(workspaceId)
      setResources(data.resources)
    } catch (e) {
      toast({ variant: 'destructive', title: '리소스 목록 조회 실패', description: getApiErrorMessage(e, '리소스 목록을 불러올 수 없습니다.') })
      setResources([])
    } finally {
      setLoading(false)
    }
  }

  const handleProceed = () => {
    if (mode === 'selective' && selected.size === 0) {
      toast({ variant: 'destructive', title: '삭제할 리소스를 선택하세요.' })
      return
    }
    setConfirmOpen(true)
  }

  const targetResources = mode === 'selective' ? Array.from(selected) : []

  const isEmpty = !loading && resources.length === 0

  return (
    <>
      <Dialog open={open && !confirmOpen} onOpenChange={onOpenChange}>
        <DialogContent className="max-w-lg">
          <DialogHeader>
            <DialogTitle>Destroy — {workspaceName}</DialogTitle>
            <DialogDescription>인프라 리소스를 삭제합니다. 삭제 모드를 선택하세요.</DialogDescription>
          </DialogHeader>

          {loading ? (
            <div className="flex justify-center py-8">
              <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
            </div>
          ) : isEmpty ? (
            <div className="py-8 text-center text-sm text-muted-foreground">
              현재 관리 중인 리소스가 없습니다
            </div>
          ) : (
            <div className="space-y-4">
              <div className="space-y-2">
                <label className="text-sm font-medium">삭제 모드</label>
                <div className="flex gap-4" role="radiogroup" aria-label="삭제 모드 선택">
                  <label className="flex items-center gap-2 text-sm cursor-pointer">
                    <input
                      type="radio"
                      name="destroy-mode"
                      value="all"
                      checked={mode === 'all'}
                      onChange={() => setMode('all')}
                      className="accent-primary"
                    />
                    전체 삭제
                  </label>
                  <label className="flex items-center gap-2 text-sm cursor-pointer">
                    <input
                      type="radio"
                      name="destroy-mode"
                      value="selective"
                      checked={mode === 'selective'}
                      onChange={() => setMode('selective')}
                      className="accent-primary"
                    />
                    선택적 삭제
                  </label>
                </div>
              </div>

              {mode === 'selective' && (
                <StateResourceList
                  resources={resources}
                  selected={selected}
                  onSelectionChange={setSelected}
                />
              )}
            </div>
          )}

          <DialogFooter>
            <Button variant="outline" onClick={() => onOpenChange(false)}>취소</Button>
            <Button variant="destructive" onClick={handleProceed} disabled={isEmpty}>
              다음
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <DestroyConfirmDialog
        workspaceId={workspaceId}
        workspaceName={workspaceName}
        targetResources={targetResources}
        open={confirmOpen}
        onOpenChange={open => {
          setConfirmOpen(open)
          if (!open) onOpenChange(false)
        }}
        onRunCreated={onRunCreated}
      />
    </>
  )
}
