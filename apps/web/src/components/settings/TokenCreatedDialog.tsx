import { useState } from 'react'
import { Copy, Check, AlertTriangle } from 'lucide-react'
import {
  Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter, DialogDescription,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import type { TokenCreateResponse } from '@/types'

interface TokenCreatedDialogProps {
  open: boolean
  token: TokenCreateResponse | null
  onClose: () => void
}

/** 생성된 토큰 표시 다이얼로그 (1회만 표시) */
export function TokenCreatedDialog({ open, token, onClose }: TokenCreatedDialogProps) {
  const [copied, setCopied] = useState(false)

  async function handleCopy() {
    if (!token) return
    await navigator.clipboard.writeText(token.token)
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  function handleOpenChange(v: boolean) {
    if (!v) {
      setCopied(false)
      onClose()
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>토큰이 생성되었습니다</DialogTitle>
          <DialogDescription>아래 토큰을 안전한 곳에 복사해 두세요.</DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          <div className="flex items-center gap-2 rounded-md border bg-muted/50 p-3">
            <code className="flex-1 break-all text-sm font-mono">
              {token?.token}
            </code>
            <Button size="sm" variant="ghost" onClick={handleCopy}>
              {copied ? <Check className="h-4 w-4 text-green-600" /> : <Copy className="h-4 w-4" />}
            </Button>
          </div>

          <div className="flex items-start gap-2 rounded-md border border-yellow-200 bg-yellow-50 p-3 dark:border-yellow-900 dark:bg-yellow-950">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-yellow-600" />
            <p className="text-sm text-yellow-800 dark:text-yellow-200">
              이 토큰은 다시 표시되지 않습니다. 지금 복사하여 안전한 곳에 보관하세요.
            </p>
          </div>
        </div>

        <DialogFooter>
          <Button onClick={() => handleOpenChange(false)}>
            확인
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
