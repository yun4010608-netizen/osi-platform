import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { useToast } from '@/hooks/use-toast'

interface RecoveryCodeDisplayProps {
  codes: string[]
}

/** 복구 코드 표시, 다운로드, 클립보드 복사 */
export function RecoveryCodeDisplay({ codes }: RecoveryCodeDisplayProps) {
  const { toast } = useToast()
  const [copied, setCopied] = useState(false)

  const codesText = codes.join('\n')

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(codesText)
      setCopied(true)
      toast({ title: '복구 코드가 클립보드에 복사되었습니다.' })
      setTimeout(() => setCopied(false), 2000)
    } catch {
      toast({ variant: 'destructive', title: '복사 실패' })
    }
  }

  const handleDownload = () => {
    const blob = new Blob([codesText], { type: 'text/plain' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'recovery-codes.txt'
    a.click()
    URL.revokeObjectURL(url)
  }

  return (
    <div className="space-y-3">
      <div className="rounded-md border bg-muted/50 p-4 font-mono text-sm space-y-1">
        {codes.map((code, i) => (
          <div key={i}>{code}</div>
        ))}
      </div>
      <div className="flex gap-2">
        <Button size="sm" variant="outline" onClick={handleCopy}>
          {copied ? '복사됨' : '클립보드 복사'}
        </Button>
        <Button size="sm" variant="outline" onClick={handleDownload}>
          다운로드
        </Button>
      </div>
    </div>
  )
}
