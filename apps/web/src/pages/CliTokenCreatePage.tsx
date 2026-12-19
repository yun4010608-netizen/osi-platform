import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { Terminal, CheckCircle2, Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Card, CardContent, CardDescription, CardHeader, CardTitle,
} from '@/components/ui/card'
import {
  Select, SelectContent, SelectItem, SelectTrigger, SelectValue,
} from '@/components/ui/select'
import api from '@/services/api'

const EXPIRY_OPTIONS = [
  { value: '0.04', label: '1시간 (기본)' },
  { value: '1', label: '1일' },
  { value: '7', label: '7일' },
  { value: '30', label: '30일' },
  { value: '90', label: '90일' },
]

/** CLI 토큰 생성 페이지 — AJAX + 링크 클릭 방식 */
export default function CliTokenCreatePage() {
  const [searchParams] = useSearchParams()
  const [status, setStatus] = useState<'idle' | 'loading' | 'success' | 'error'>('idle')
  const [errorMessage, setErrorMessage] = useState('')
  const [description, setDescription] = useState('CLI login으로 생성됨')
  const [expiryDays, setExpiryDays] = useState('0.04')
  const [callbackUrl, setCallbackUrl] = useState('')
  const codeChallenge = searchParams.get('code_challenge') ?? ''
  const redirectUri = searchParams.get('redirect_uri') ?? ''

  const handleConfirm = async () => {
    setStatus('loading')
    setErrorMessage('')
    try {
      const { data } = await api.post<{ redirect_uri: string; code: string }>(
        '/v1/auth/cli/authorize',
        { code_challenge: codeChallenge, redirect_uri: redirectUri,
          description, expiry_days: Number(expiryDays) },
      )
      setCallbackUrl(data.redirect_uri)
      setStatus('success')
    } catch (err: unknown) {
      setStatus('error')
      setErrorMessage(err instanceof Error ? err.message : '토큰 발급 중 오류가 발생했습니다.')
    }
  }
  if (status === 'success') {
    return (
      <div className="flex min-h-[60vh] items-center justify-center">
        <Card className="w-full max-w-md text-center">
          <CardHeader>
            <div className="mx-auto mb-2 flex h-12 w-12 items-center justify-center rounded-full bg-green-100 dark:bg-green-900/30">
              <CheckCircle2 className="h-6 w-6 text-green-600 dark:text-green-400" />
            </div>
            <CardTitle className="text-xl">토큰 발급 완료</CardTitle>
            <CardDescription>아래 버튼을 클릭하여 CLI 인증을 완료하세요.</CardDescription>
          </CardHeader>
          <CardContent className="space-y-3">
            <a href={callbackUrl}
              className="inline-flex w-full items-center justify-center rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground hover:bg-primary/90">
              CLI로 인증 코드 전달하기
            </a>
            <p className="text-xs text-muted-foreground">
              버튼 클릭 후 터미널에서 인증이 완료됩니다.
            </p>
          </CardContent>
        </Card>
      </div>
    )
  }
  return (
    <div className="flex min-h-[60vh] items-center justify-center">
      <Card className="w-full max-w-md">
        <CardHeader className="text-center">
          <div className="mx-auto mb-2 flex h-12 w-12 items-center justify-center rounded-full bg-muted">
            <Terminal className="h-6 w-6" />
          </div>
          <CardTitle className="text-xl">CLI 인증</CardTitle>
          <CardDescription>CLI 인증을 위한 API 토큰을 생성합니다</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          <div className="space-y-2">
            <Label htmlFor="desc">토큰 설명</Label>
            <Input id="desc" value={description} onChange={(e) => setDescription(e.target.value)}
              placeholder="예: 개발 환경 CLI용" disabled={status === 'loading'} />
          </div>
          <div className="space-y-2">
            <Label htmlFor="expiry">만료 기간</Label>
            <Select value={expiryDays} onValueChange={setExpiryDays} disabled={status === 'loading'}>
              <SelectTrigger id="expiry"><SelectValue /></SelectTrigger>
              <SelectContent>
                {EXPIRY_OPTIONS.map((o) => (
                  <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {errorMessage && <p className="text-sm text-destructive">{errorMessage}</p>}
          <Button onClick={handleConfirm}
            disabled={status === 'loading' || !codeChallenge || !redirectUri || !description.trim()}
            className="w-full">
            {status === 'loading'
              ? <><Loader2 className="mr-2 h-4 w-4 animate-spin" />처리 중...</>
              : '토큰 생성'}
          </Button>
          {(!codeChallenge || !redirectUri) && (
            <p className="text-xs text-muted-foreground text-center">
              필수 파라미터가 누락되었습니다. opentofu login 명령을 다시 실행해주세요.
            </p>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
