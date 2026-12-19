import { useState } from 'react'
import { Loader2, AlertTriangle } from 'lucide-react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { runApi } from '@/services/run-api'
import { useToast } from '@/hooks/use-toast'
import { getApiErrorMessage } from '@/utils/api-error'
import { useNavigate } from 'react-router-dom'

interface DestroyConfirmDialogProps {
  workspaceId: string
  workspaceName: string
  targetResources: string[]
  open: boolean
  onOpenChange: (open: boolean) => void
  onRunCreated?: () => void
}

/** Destroy 확인 다이얼로그 (Workspace 이름 입력 확인) */
export function DestroyConfirmDialog({
  workspaceId, workspaceName, targetResources, open, onOpenChange, onRunCreated,
}: DestroyConfirmDialogProps) {
  const { toast } = useToast()
  const navigate = useNavigate()
  const [confirmName, setConfirmName] = useState('')
  const [loading, setLoading] = useState(false)

  const isMatch = confirmName === workspaceName

  const handleDestroy = async () => {
    if (!isMatch) return
    setLoading(true)
    try {
      const { data } = await runApi.create({
        workspace_id: workspaceId,
        operation: 'destroy',
        target_resources: targetResources.length > 0 ? targetResources : undefined,
      })
      toast({ title: 'Destroy Run이 생성되었습니다.' })
      onOpenChange(false)
      onRunCreated?.()
      navigate(`/workspaces/${workspaceId}?tab=runs&run=${data.id}`)
    } catch (e) {
      toast({ variant: 'destructive', title: 'Destroy 실행 실패', description: getApiErrorMessage(e, 'Destroy Run을 생성할 수 없습니다.') })
    } finally {
      setLoading(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={v => { if (!v) { setConfirmName(''); onOpenChange(false) } }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2 text-destructive">
            <AlertTriangle className="h-5 w-5" />
            Destroy 확인
          </DialogTitle>
          <DialogDescription>
            이 작업은 인프라 리소스를 삭제합니다. 되돌릴 수 없습니다.
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          {targetResources.length > 0 && (
            <div className="space-y-1">
              <p className="text-sm font-medium">삭제 대상 ({targetResources.length}개)</p>
              <div className="max-h-32 overflow-y-auto rounded-md border bg-muted/30 p-2 font-mono text-xs space-y-0.5">
                {targetResources.map(addr => (
                  <div key={addr} className="text-red-600 dark:text-red-400">{addr}</div>
                ))}
              </div>
            </div>
          )}

          <div className="space-y-2">
            <Label htmlFor="confirm-name">
              확인을 위해 Workspace 이름을 입력하세요: <span className="font-mono font-bold">{workspaceName}</span>
            </Label>
            <Input
              id="confirm-name"
              value={confirmName}
              onChange={e => setConfirmName(e.target.value)}
              placeholder={workspaceName}
              disabled={loading}
              autoFocus
            />
          </div>
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={() => { setConfirmName(''); onOpenChange(false) }} disabled={loading}>
            취소
          </Button>
          <Button variant="destructive" onClick={handleDestroy} disabled={!isMatch || loading}>
            {loading && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
            Destroy 실행
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
