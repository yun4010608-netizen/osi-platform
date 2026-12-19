/**
 * GitHub App Manifest Flow 콜백 페이지.
 *
 * GitHub에서 앱 생성 후 이 페이지로 리다이렉트된다.
 * URL에 ?code=xxx 파라미터가 포함되며, 이를 백엔드로 전달하여
 * App credentials를 교환하고 VCS Provider를 자동 생성한다.
 */
import { useEffect, useState } from 'react'
import { useSearchParams, useNavigate } from 'react-router-dom'
import { Loader2, CheckCircle2, XCircle } from 'lucide-react'
import { Card, CardContent } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { adminApi } from '@/services/admin-api'

export default function VCSCallbackPage() {
  const [searchParams] = useSearchParams()
  const navigate = useNavigate()
  const [status, setStatus] = useState<'loading' | 'success' | 'error'>('loading')
  const [message, setMessage] = useState('')

   
  useEffect(() => {
    const code = searchParams.get('code')
    const state = sessionStorage.getItem('vcs_manifest_state')

    if (!code) {
      // eslint-disable-next-line react-hooks/set-state-in-effect -- early return for missing code param
      setStatus('error')
      setMessage('GitHub에서 code를 받지 못했습니다.')
      return
    }

    if (!state) {
      setStatus('error')
      setMessage('세션 state가 없습니다. 다시 시도해 주세요.')
      return
    }

    adminApi
      .manifestCallback({ code, state })
      .then(({ data }) => {
        sessionStorage.removeItem('vcs_manifest_state')
        if (data.success) {
          setStatus('success')
          setMessage(data.message)
        } else {
          setStatus('error')
          setMessage(data.message)
        }
      })
      .catch(() => {
        setStatus('error')
        setMessage('콜백 처리 중 오류가 발생했습니다.')
      })
  }, [searchParams])

  return (
    <div className="flex items-center justify-center min-h-[60vh]">
      <Card className="w-full max-w-md">
        <CardContent className="pt-8 pb-6 flex flex-col items-center gap-4 text-center">
          {status === 'loading' && (
            <>
              <Loader2 className="h-10 w-10 animate-spin text-muted-foreground" />
              <p className="text-sm text-muted-foreground">GitHub App을 등록하고 있습니다...</p>
            </>
          )}
          {status === 'success' && (
            <>
              <CheckCircle2 className="h-10 w-10 text-green-600" />
              <p className="text-sm font-medium">{message}</p>
              <Button onClick={() => navigate('/settings?tab=vcs')}>
                VCS 연동 설정으로 이동
              </Button>
            </>
          )}
          {status === 'error' && (
            <>
              <XCircle className="h-10 w-10 text-red-600" />
              <p className="text-sm text-red-700">{message}</p>
              <Button variant="outline" onClick={() => navigate('/settings?tab=vcs')}>
                돌아가기
              </Button>
            </>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
