import { useState } from 'react'
import { Skeleton } from '@/components/ui/skeleton'
import { AlertCircle, Plus, X } from 'lucide-react'
import { useAuthSettings } from '@/hooks/useAuthSettings'
import { AuthProviderCard } from './AuthProviderCard'
import { GoogleOAuthForm } from './GoogleOAuthForm'
import { SAMLConfigForm } from './SAMLConfigForm'
import { SAMLServiceProviderInfo } from './SAMLServiceProviderInfo'
import { TestConnectionButton } from './TestConnectionButton'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Switch } from '@/components/ui/switch'
import { Label } from '@/components/ui/label'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { validateEmailFormat } from '@/utils/auth-validation'
import { getApiErrorMessage } from '@/utils/api-error'

/** 인증 설정 탭 */
export function AuthSettingsTab() {
  const {
    settings, loading, error,
    updateGoogle, disableGoogle,
    updateSAML, disableSAML, testSAML,
    updateLocalAuth, updateEmailWhitelist, updateSessionTimeout,
  } = useAuthSettings()

  const [newWhitelistEntry, setNewWhitelistEntry] = useState('')
  const [whitelistError, setWhitelistError] = useState<string | null>(null)
  const [localAuthError, setLocalAuthError] = useState<string | null>(null)
  const [sessionTimeoutMinutes, setSessionTimeoutMinutes] = useState<string>('')
  const [refreshTokenDays, setRefreshTokenDays] = useState<string>('')
  const [sessionError, setSessionError] = useState<string | null>(null)
  const [sessionSaving, setSessionSaving] = useState(false)

  if (loading) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-48 w-full" />
        <Skeleton className="h-48 w-full" />
      </div>
    )
  }

  if (error) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 py-12 text-muted-foreground">
        <AlertCircle className="h-8 w-8" />
        <p className="text-sm">{error}</p>
      </div>
    )
  }

  const isOAuthEnabled = settings?.google_oauth?.enabled ?? false

  const handleLocalAuthToggle = async (checked: boolean) => {
    setLocalAuthError(null)
    if (!checked && !isOAuthEnabled) {
      setLocalAuthError('OAuth가 활성화되어야 로컬 인증을 비활성화할 수 있습니다')
      return
    }
    try {
      await updateLocalAuth(checked)
    } catch (err: unknown) {
      setLocalAuthError(getApiErrorMessage(err, '로컬 인증 설정 변경에 실패했습니다.'))
    }
  }

  const handleAddWhitelistEntry = async () => {
    setWhitelistError(null)
    const entry = newWhitelistEntry.trim()
    if (!entry) return

    if (!validateEmailFormat(entry)) {
      setWhitelistError('유효한 이메일(user@domain.com) 또는 도메인(@domain.com) 형식을 입력하세요.')
      return
    }

    const current = settings?.email_whitelist ?? []
    if (current.some(e => e.toLowerCase() === entry.toLowerCase())) {
      setWhitelistError('이미 등록된 항목입니다.')
      return
    }

    try {
      await updateEmailWhitelist([...current, entry])
      setNewWhitelistEntry('')
    } catch (err: unknown) {
      setWhitelistError(getApiErrorMessage(err, '화이트리스트 추가에 실패했습니다.'))
    }
  }

  const handleRemoveWhitelistEntry = async (entry: string) => {
    setWhitelistError(null)
    const current = settings?.email_whitelist ?? []
    try {
      await updateEmailWhitelist(current.filter(e => e !== entry))
    } catch (err: unknown) {
      setWhitelistError(getApiErrorMessage(err, '화이트리스트 삭제에 실패했습니다.'))
    }
  }

  const methods: { name: string; on: boolean; note: string }[] = [
    {
      name: '로컬 계정',
      on: settings?.local_auth_enabled !== false,
      note: '아이디 · 비밀번호. 외부 로그인이 막혔을 때를 위해 켜 두는 것을 권장합니다',
    },
    { name: 'Google OAuth', on: isOAuthEnabled, note: 'Google 계정으로 로그인 (허용 이메일 목록으로 제한)' },
    { name: 'SAML 2.0', on: settings?.saml?.enabled ?? false, note: 'Okta, Entra ID 등 IdP 메타데이터로 연결' },
  ]

  return (
    <div className="flex flex-col gap-4">
      <section aria-labelledby="login-methods-h" className="overflow-hidden rounded-card border bg-card">
        <h2 id="login-methods-h" className="px-5 py-4 text-base font-semibold">로그인 방식</h2>
        <ul>
          {methods.map((m) => (
            <li key={m.name} className="flex flex-wrap items-center justify-between gap-3 border-t border-line-soft px-5 py-3 dark:border-border">
              <span className="flex min-w-0 flex-col">
                <span className="text-sm font-medium">{m.name}</span>
                <span className="text-xs text-muted-foreground">{m.note}</span>
              </span>
              <span
                className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-semibold ${
                  m.on ? 'bg-success-bg text-success' : 'bg-neutral-bg text-neutral'
                }`}
              >
                <span aria-hidden="true" className={`h-1.5 w-1.5 rounded-full ${m.on ? 'bg-success' : 'bg-neutral-dot'}`} />
                {m.on ? '사용 중' : '꺼짐'}
              </span>
            </li>
          ))}
        </ul>
      </section>

      <AuthProviderCard
        title="Google OAuth"
        description="Google 계정을 사용한 SSO 로그인을 설정합니다."
        enabled={isOAuthEnabled}
      >
        <GoogleOAuthForm
          config={settings?.google_oauth ?? null}
          onSave={updateGoogle}
          onDisable={disableGoogle}
        />
      </AuthProviderCard>

      {/* 로컬 인증 토글 - 항상 표시, OAuth 비활성화 시 끄기 불가 */}
      <Card>
        <CardHeader>
          <div className="flex items-center justify-between">
            <CardTitle className="text-base">로컬 인증 (ID/Password)</CardTitle>
            <Badge variant={settings?.local_auth_enabled !== false ? 'default' : 'secondary'}>
              {settings?.local_auth_enabled !== false ? '사용 중' : '꺼짐'}
            </Badge>
          </div>
          <CardDescription>
            ID/Password 기반 로컬 로그인을 비활성화하면 OAuth 로그인만 사용할 수 있습니다.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <div className="flex items-center gap-3">
            <Switch
              id="local-auth-toggle"
              checked={settings?.local_auth_enabled !== false}
              onCheckedChange={handleLocalAuthToggle}
              disabled={!isOAuthEnabled && settings?.local_auth_enabled !== false}
            />
            <Label htmlFor="local-auth-toggle">로컬 인증 활성화</Label>
          </div>
          {localAuthError && (
            <p className="mt-2 text-sm text-destructive">{localAuthError}</p>
          )}
        </CardContent>
      </Card>

      {/* 이메일 화이트리스트 관리 - OAuth 활성화 시에만 표시 */}
      {isOAuthEnabled && (<Card>
        <CardHeader>
          <CardTitle className="text-base">이메일 화이트리스트</CardTitle>
          <CardDescription>
            OAuth 로그인 시 허용할 이메일 주소 또는 도메인을 관리합니다. 비어있으면 모든 이메일이 허용됩니다.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex gap-2">
            <Input
              value={newWhitelistEntry}
              onChange={e => {
                setNewWhitelistEntry(e.target.value)
                setWhitelistError(null)
              }}
              placeholder="user@example.com 또는 @example.com"
              onKeyDown={e => {
                if (e.key === 'Enter') {
                  e.preventDefault()
                  handleAddWhitelistEntry()
                }
              }}
            />
            <Button
              type="button"
              size="sm"
              onClick={handleAddWhitelistEntry}
              disabled={!newWhitelistEntry.trim()}
            >
              <Plus className="h-4 w-4 mr-1" />
              추가
            </Button>
          </div>
          {whitelistError && (
            <p className="text-sm text-destructive">{whitelistError}</p>
          )}
          {(settings?.email_whitelist ?? []).length > 0 && (
            <div className="flex flex-wrap gap-2">
              {settings!.email_whitelist.map(entry => (
                <Badge key={entry} variant="outline" className="gap-1 py-1">
                  {entry}
                  <button
                    type="button"
                    onClick={() => handleRemoveWhitelistEntry(entry)}
                    className="ml-1 hover:text-destructive"
                    aria-label={`${entry} 삭제`}
                  >
                    <X className="h-3 w-3" />
                  </button>
                </Badge>
              ))}
            </div>
          )}
        </CardContent>
      </Card>)}

      <AuthProviderCard
        title="SAML 2.0"
        description="SAML 기반 SSO 로그인을 설정합니다."
        enabled={settings?.saml?.enabled ?? false}
      >
        <SAMLServiceProviderInfo />
        <SAMLConfigForm
          config={settings?.saml ?? null}
          onSave={updateSAML}
          onDisable={disableSAML}
        />
        <div className="mt-4">
          <TestConnectionButton onTest={testSAML} />
        </div>
      </AuthProviderCard>

      {/* 세션 타임아웃 설정 */}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">세션 타임아웃</CardTitle>
          <CardDescription>
            사용자 세션의 만료 시간을 설정합니다. 액세스 토큰과 리프레시 토큰의 유효 기간을 조정할 수 있습니다.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="grid grid-cols-2 gap-4">
            <div className="space-y-2">
              <Label htmlFor="session-timeout">액세스 토큰 만료 (분)</Label>
              <Select
                value={sessionTimeoutMinutes || String(settings?.session_timeout_minutes ?? 30)}
                onValueChange={setSessionTimeoutMinutes}
              >
                <SelectTrigger id="session-timeout">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="15">15분</SelectItem>
                  <SelectItem value="30">30분</SelectItem>
                  <SelectItem value="60">1시간</SelectItem>
                  <SelectItem value="120">2시간</SelectItem>
                  <SelectItem value="240">4시간</SelectItem>
                  <SelectItem value="480">8시간</SelectItem>
                  <SelectItem value="720">12시간</SelectItem>
                  <SelectItem value="1440">24시간</SelectItem>
                </SelectContent>
              </Select>
              <p className="text-xs text-muted-foreground">로그인 후 재인증 없이 사용할 수 있는 시간</p>
            </div>
            <div className="space-y-2">
              <Label htmlFor="refresh-token-days">리프레시 토큰 만료 (일)</Label>
              <Select
                value={refreshTokenDays || String(settings?.refresh_token_expire_days ?? 7)}
                onValueChange={setRefreshTokenDays}
              >
                <SelectTrigger id="refresh-token-days">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="1">1일</SelectItem>
                  <SelectItem value="3">3일</SelectItem>
                  <SelectItem value="7">7일</SelectItem>
                  <SelectItem value="14">14일</SelectItem>
                  <SelectItem value="30">30일</SelectItem>
                  <SelectItem value="60">60일</SelectItem>
                  <SelectItem value="90">90일</SelectItem>
                </SelectContent>
              </Select>
              <p className="text-xs text-muted-foreground">자동 로그인이 유지되는 최대 기간</p>
            </div>
          </div>
          {sessionError && (
            <p className="text-sm text-destructive">{sessionError}</p>
          )}
          <Button
            size="sm"
            disabled={sessionSaving}
            onClick={async () => {
              setSessionError(null)
              setSessionSaving(true)
              try {
                const minutes = Number(sessionTimeoutMinutes || settings?.session_timeout_minutes || 30)
                const days = Number(refreshTokenDays || settings?.refresh_token_expire_days || 7)
                await updateSessionTimeout(minutes, days)
                setSessionTimeoutMinutes('')
                setRefreshTokenDays('')
              } catch (err: unknown) {
                setSessionError(getApiErrorMessage(err, '세션 타임아웃 설정 변경에 실패했습니다.'))
              } finally {
                setSessionSaving(false)
              }
            }}
          >
            {sessionSaving ? '저장 중...' : '저장'}
          </Button>
        </CardContent>
      </Card>
    </div>
  )
}
