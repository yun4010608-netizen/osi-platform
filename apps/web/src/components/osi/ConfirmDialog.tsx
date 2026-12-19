import { useEffect, useState, type ReactNode } from 'react'
import { Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle,
} from '@/components/ui/dialog'

interface ConfirmDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  description: ReactNode
  confirmLabel: string
  onConfirm: () => void
  busy?: boolean
  /** 되돌릴 수 없는 동작이면 빨간 버튼 */
  destructive?: boolean
  /** 이 글자(예: 워크스페이스 이름)를 그대로 입력해야 확인된다. State 를 엇갈리게 할 수 있는 동작에 쓴다 */
  confirmText?: string
}

/** 확인 대화 상자 (window.confirm 대신, 키보드 · 스크린 리더로도 쓸 수 있게) */
export function ConfirmDialog({
  open, onOpenChange, title, description, confirmLabel, onConfirm, busy = false, destructive = false, confirmText,
}: ConfirmDialogProps) {
  const [typed, setTyped] = useState('')
  useEffect(() => {
    if (!open) setTyped('')
  }, [open])
  const matched = !confirmText || typed === confirmText

  return (
    <Dialog open={open} onOpenChange={(v) => !busy && onOpenChange(v)}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription asChild>
            <div className="text-sm text-muted-foreground">{description}</div>
          </DialogDescription>
        </DialogHeader>
        {confirmText && (
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="confirm-dialog-text">
              확인하려면 <span className="font-mono">{confirmText}</span> 를 입력하세요
            </Label>
            <Input
              id="confirm-dialog-text"
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
              autoComplete="off"
              disabled={busy}
            />
          </div>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>취소</Button>
          <Button variant={destructive ? 'destructive' : 'default'} onClick={onConfirm} disabled={busy || !matched}>
            {busy && <Loader2 className="h-4 w-4 animate-spin" />}
            {confirmLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
