import { useState } from 'react'
import { CheckCircle, XCircle } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { getApiErrorMessage } from '@/utils/api-error'

interface TestConnectionButtonProps {
  onTest: () => Promise<{ reachable: boolean; message: string }>
}

/** SAML 연결 테스트 버튼 */
export function TestConnectionButton({ onTest }: TestConnectionButtonProps) {
  const [testing, setTesting] = useState(false)
  const [result, setResult] = useState<{ reachable: boolean; message: string } | null>(null)

  async function handleTest() {
    setTesting(true)
    setResult(null)
    try {
      const res = await onTest()
      setResult(res)
    } catch (err: unknown) {
      setResult({ reachable: false, message: getApiErrorMessage(err, '연결 테스트에 실패했습니다.') })
    } finally {
      setTesting(false)
    }
  }

  return (
    <div className="space-y-2">
      <Button type="button" variant="outline" onClick={handleTest} disabled={testing}>
        {testing ? '테스트 중...' : '연결 테스트'}
      </Button>
      {result && (
        <div className="flex items-center gap-2 text-sm">
          {result.reachable ? (
            <CheckCircle className="h-4 w-4 text-success" />
          ) : (
            <XCircle className="h-4 w-4 text-destructive" />
          )}
          <span className={result.reachable ? 'text-success' : 'text-danger'}>
            {result.message}
          </span>
        </div>
      )}
    </div>
  )
}
