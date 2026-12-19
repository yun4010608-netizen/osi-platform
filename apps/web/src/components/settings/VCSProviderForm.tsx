import { useState, useEffect, type FormEvent } from 'react'
import { ArrowLeft, Loader2, CheckCircle2, XCircle, Trash2, ExternalLink, Info } from 'lucide-react'
import { Card, CardHeader, CardTitle, CardContent } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { Badge } from '@/components/ui/badge'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from '@/components/ui/dialog'
import { useToast } from '@/hooks/use-toast'
import { useVCSProviders } from '@/hooks/useVCSProviders'
import type { VCSProviderCreateRequest, VCSProviderUpdateRequest, VCSConnectionTestResult } from '@/types'

const MASKED_PLACEHOLDER = '••••••••'

interface VCSProviderFormProps {
  /** Provider ID for edit mode; omit for create mode */
  providerId?: string
  /** Callback to return to the list view */
  onBack: () => void
}

interface FieldErrors {
  [field: string]: string
}

export function VCSProviderForm({ providerId, onBack }: VCSProviderFormProps) {
  const isEdit = Boolean(providerId)
  const { createProvider, updateProvider, deleteProvider, getProvider, testConnection, saving, deleting, testing } = useVCSProviders()
  const { toast } = useToast()

  // Delete confirmation dialog
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false)

  // Connection test result
  const [testResult, setTestResult] = useState<VCSConnectionTestResult | null>(null)

  // Form fields
  const [name, setName] = useState('')
  const [appId, setAppId] = useState('')
  const [appName, setAppName] = useState('')
  const [privateKeyPem, setPrivateKeyPem] = useState('')
  const [webhookSecret, setWebhookSecret] = useState('')
  const [clientId, setClientId] = useState('')
  const [clientSecret, setClientSecret] = useState('')
  const [installationId, setInstallationId] = useState('')

  // Track which sensitive fields the user has touched in edit mode
  const [touchedSensitive, setTouchedSensitive] = useState<Set<string>>(new Set())

  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({})
  const [loadingProvider, setLoadingProvider] = useState(false)

  // Load existing provider data in edit mode
  useEffect(() => {
    if (!providerId) return
    let cancelled = false
    setLoadingProvider(true)
    getProvider(providerId)
      .then((p) => {
        if (cancelled) return
        setName(p.name)
        setAppId(String(p.app_id))
        setAppName(p.app_name)
        setInstallationId(p.installation_id != null ? String(p.installation_id) : '')
      })
      .catch(() => {
        if (!cancelled) {
          toast({ variant: 'destructive', title: 'VCS Provider를 불러올 수 없습니다.' })
        }
      })
      .finally(() => { if (!cancelled) setLoadingProvider(false) })
    return () => { cancelled = true }
  }, [providerId, getProvider, toast])

  /** Mark a sensitive field as touched when user types in it */
  const handleSensitiveChange = (field: string, value: string, setter: (v: string) => void) => {
    setter(value)
    setTouchedSensitive((prev) => {
      const next = new Set(prev)
      if (value) {
        next.add(field)
      } else {
        next.delete(field)
      }
      return next
    })
    // Clear field error on change
    if (fieldErrors[field]) {
      setFieldErrors((prev) => { const next = { ...prev }; delete next[field]; return next })
    }
  }

  /** Client-side required field validation */
  const validate = (): boolean => {
    const errors: FieldErrors = {}
    if (!name.trim()) errors.name = '이름은 필수입니다.'
    if (!appId.trim()) errors.app_id = 'App ID는 필수입니다.'
    else if (!/^\d+$/.test(appId.trim())) errors.app_id = 'App ID는 숫자여야 합니다.'
    if (!appName.trim()) errors.app_name = 'App Name은 필수입니다.'
    if (!isEdit && !privateKeyPem.trim()) errors.private_key_pem = 'Private Key PEM은 필수입니다.'
    if (installationId.trim() && !/^\d+$/.test(installationId.trim())) {
      errors.installation_id = 'Installation ID는 숫자여야 합니다.'
    }
    setFieldErrors(errors)
    return Object.keys(errors).length === 0
  }

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setFieldErrors({})
    if (!validate()) return

    try {
      if (isEdit && providerId) {
        // Build update payload — only include changed sensitive fields
        const payload: VCSProviderUpdateRequest = {
          name: name.trim(),
          app_id: Number(appId),
          app_name: appName.trim(),
        }
        if (installationId.trim()) payload.installation_id = Number(installationId)
        // Only include sensitive fields if user entered new values
        if (touchedSensitive.has('private_key_pem') && privateKeyPem) {
          payload.private_key_pem = privateKeyPem
        }
        if (touchedSensitive.has('webhook_secret') && webhookSecret) {
          payload.webhook_secret = webhookSecret
        }
        if (touchedSensitive.has('client_secret') && clientSecret) {
          payload.client_secret = clientSecret
        }
        // client_id is not sensitive but include if present
        if (clientId.trim()) payload.client_id = clientId.trim()

        await updateProvider(providerId, payload)
        toast({ title: 'VCS Provider가 수정되었습니다.' })
        onBack()
      } else {
        const payload: VCSProviderCreateRequest = {
          name: name.trim(),
          app_id: Number(appId),
          app_name: appName.trim(),
          private_key_pem: privateKeyPem,
        }
        if (webhookSecret.trim()) payload.webhook_secret = webhookSecret.trim()
        if (clientId.trim()) payload.client_id = clientId.trim()
        if (clientSecret.trim()) payload.client_secret = clientSecret.trim()
        if (installationId.trim()) payload.installation_id = Number(installationId)

        await createProvider(payload)
        toast({ title: 'VCS Provider가 등록되었습니다.' })
        onBack()
      }
    } catch (err: unknown) {
      const axiosErr = err as { response?: { status?: number; data?: { detail?: string | Array<{ loc?: string[]; msg?: string }> } } }
      const status = axiosErr?.response?.status
      const data = axiosErr?.response?.data

      if (status === 409) {
        setFieldErrors({ name: '이미 사용 중인 이름입니다.' })
      } else if (status === 422 && Array.isArray(data?.detail)) {
        const errors: FieldErrors = {}
        for (const item of data.detail) {
          const field = item.loc?.[item.loc.length - 1]
          if (field) errors[field] = item.msg ?? ''
        }
        setFieldErrors(errors)
      } else {
        toast({
          variant: 'destructive',
          title: isEdit ? '수정 실패' : '등록 실패',
          description: (typeof data?.detail === 'string' ? data.detail : null) || '요청을 처리할 수 없습니다.',
        })
      }
    }
  }

  const handleTestConnection = async () => {
    if (!providerId) return
    setTestResult(null)
    try {
      const result = await testConnection(providerId)
      setTestResult(result)
    } catch {
      setTestResult({ success: false, message: '연결 테스트 요청에 실패했습니다.' })
    }
  }

  const handleDelete = async () => {
    if (!providerId) return
    try {
      await deleteProvider(providerId)
      toast({ title: 'VCS Provider가 삭제되었습니다.' })
      onBack()
    } catch {
      toast({ variant: 'destructive', title: 'VCS Provider 삭제에 실패했습니다.' })
    } finally {
      setDeleteDialogOpen(false)
    }
  }

  if (loadingProvider) {
    return (
      <div className="flex items-center justify-center py-12">
        <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
      </div>
    )
  }

  return (
    <div className="space-y-4">
      <Button variant="ghost" size="sm" onClick={onBack}>
        <ArrowLeft className="mr-1 h-4 w-4" />
        뒤로
      </Button>

      {/* GitHub App 등록 가이드 — 생성 모드에서만 표시 */}
      {!isEdit && (
        <Card className="border-info/30 bg-info-bg">
          <CardContent className="pt-5 pb-4">
            <div className="flex gap-3">
              <Info className="h-5 w-5 mt-0.5 shrink-0 text-info" />
              <div className="space-y-2 text-sm">
                <p className="font-medium text-info">GitHub App을 먼저 생성해야 합니다</p>
                <ol className="list-decimal list-inside space-y-1 text-ink-2 dark:text-muted-foreground">
                  <li>
                    GitHub 조직의{' '}
                    <a
                      href="https://github.com/organizations/{org}/settings/apps/new"
                      target="_blank"
                      rel="noopener noreferrer"
                      className="underline inline-flex items-center gap-0.5"
                    >
                      Settings → Developer settings → GitHub Apps → New GitHub App
                      <ExternalLink className="h-3 w-3" />
                    </a>
                    {' '}에서 앱을 생성합니다.
                  </li>
                  <li>앱 생성 후 표시되는 App ID, App Name을 아래에 입력합니다.</li>
                  <li>앱 설정 페이지 하단에서 Private Key를 생성(Generate)하고 다운로드된 .pem 파일 내용을 붙여넣습니다.</li>
                  <li>앱을 조직에 Install한 뒤, URL에 표시되는 Installation ID를 입력합니다.</li>
                </ol>
              </div>
            </div>
          </CardContent>
        </Card>
      )}

      <form onSubmit={handleSubmit}>
        <Card>
          <CardHeader>
            <CardTitle className="text-base">
              {isEdit ? 'VCS Provider 수정' : 'VCS Provider 등록'}
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-5">
            {/* Name */}
            <div className="space-y-2">
              <Label htmlFor="vcs-name">이름 *</Label>
              <Input
                id="vcs-name"
                value={name}
                onChange={(e) => {
                  setName(e.target.value)
                  if (fieldErrors.name) setFieldErrors((p) => { const n = { ...p }; delete n.name; return n })
                }}
                placeholder="my-github-app"
              />
              <p className="text-xs text-muted-foreground">이 플랫폼에서 사용할 식별 이름입니다. 자유롭게 지정하세요.</p>
              {fieldErrors.name && (
                <p className="text-sm text-destructive">{fieldErrors.name}</p>
              )}
            </div>

            {/* App ID & App Name */}
            <div className="grid grid-cols-2 gap-4">
              <div className="space-y-2">
                <Label htmlFor="vcs-app-id">App ID *</Label>
                <Input
                  id="vcs-app-id"
                  type="number"
                  value={appId}
                  onChange={(e) => {
                    setAppId(e.target.value)
                    if (fieldErrors.app_id) setFieldErrors((p) => { const n = { ...p }; delete n.app_id; return n })
                  }}
                  placeholder="123456"
                />
                <p className="text-xs text-muted-foreground">GitHub App 설정 페이지 상단의 "App ID" 값입니다.</p>
                {fieldErrors.app_id && (
                  <p className="text-sm text-destructive">{fieldErrors.app_id}</p>
                )}
              </div>
              <div className="space-y-2">
                <Label htmlFor="vcs-app-name">App Name *</Label>
                <Input
                  id="vcs-app-name"
                  value={appName}
                  onChange={(e) => {
                    setAppName(e.target.value)
                    if (fieldErrors.app_name) setFieldErrors((p) => { const n = { ...p }; delete n.app_name; return n })
                  }}
                  placeholder="my-org-github-app"
                />
                <p className="text-xs text-muted-foreground">GitHub App 생성 시 입력한 앱 이름입니다.</p>
                {fieldErrors.app_name && (
                  <p className="text-sm text-destructive">{fieldErrors.app_name}</p>
                )}
              </div>
            </div>

            {/* Private Key PEM */}
            <div className="space-y-2">
              <Label htmlFor="vcs-private-key">
                Private Key PEM {isEdit ? '' : '*'}
              </Label>
              <Textarea
                id="vcs-private-key"
                rows={5}
                className="font-mono text-xs"
                value={privateKeyPem}
                onChange={(e) => handleSensitiveChange('private_key_pem', e.target.value, setPrivateKeyPem)}
                placeholder={isEdit ? MASKED_PLACEHOLDER : '-----BEGIN RSA PRIVATE KEY-----\n...\n-----END RSA PRIVATE KEY-----'}
              />
              <p className="text-xs text-muted-foreground">
                GitHub App 설정 → "Private keys" 섹션에서 "Generate a private key"로 생성한 .pem 파일의 전체 내용을 붙여넣으세요.
              </p>
              {fieldErrors.private_key_pem && (
                <p className="text-sm text-destructive">{fieldErrors.private_key_pem}</p>
              )}
            </div>

            {/* Webhook Secret */}
            <div className="space-y-2">
              <Label htmlFor="vcs-webhook-secret">Webhook Secret</Label>
              <Input
                id="vcs-webhook-secret"
                type="password"
                value={webhookSecret}
                onChange={(e) => handleSensitiveChange('webhook_secret', e.target.value, setWebhookSecret)}
                placeholder={isEdit ? MASKED_PLACEHOLDER : '선택 사항'}
              />
              <p className="text-xs text-muted-foreground">
                GitHub App의 Webhook 설정에서 지정한 Secret 값입니다. Webhook을 사용하지 않으면 비워두세요.
              </p>
              {fieldErrors.webhook_secret && (
                <p className="text-sm text-destructive">{fieldErrors.webhook_secret}</p>
              )}
            </div>

            {/* Client ID & Client Secret */}
            <div className="grid grid-cols-2 gap-4">
              <div className="space-y-2">
                <Label htmlFor="vcs-client-id">Client ID</Label>
                <Input
                  id="vcs-client-id"
                  value={clientId}
                  onChange={(e) => {
                    setClientId(e.target.value)
                    if (fieldErrors.client_id) setFieldErrors((p) => { const n = { ...p }; delete n.client_id; return n })
                  }}
                  placeholder="Iv1.abc123def456"
                />
                <p className="text-xs text-muted-foreground">
                  GitHub App 설정 페이지의 "Client ID" 값입니다. OAuth 인증이 필요한 경우 입력하세요.
                </p>
                {fieldErrors.client_id && (
                  <p className="text-sm text-destructive">{fieldErrors.client_id}</p>
                )}
              </div>
              <div className="space-y-2">
                <Label htmlFor="vcs-client-secret">Client Secret</Label>
                <Input
                  id="vcs-client-secret"
                  type="password"
                  value={clientSecret}
                  onChange={(e) => handleSensitiveChange('client_secret', e.target.value, setClientSecret)}
                  placeholder={isEdit ? MASKED_PLACEHOLDER : '선택 사항'}
                />
                <p className="text-xs text-muted-foreground">
                  "Generate a new client secret"으로 생성한 값입니다. OAuth 인증이 필요한 경우 입력하세요.
                </p>
                {fieldErrors.client_secret && (
                  <p className="text-sm text-destructive">{fieldErrors.client_secret}</p>
                )}
              </div>
            </div>

            {/* Installation ID */}
            <div className="space-y-2">
              <Label htmlFor="vcs-installation-id">Installation ID</Label>
              <Input
                id="vcs-installation-id"
                type="number"
                value={installationId}
                onChange={(e) => {
                  setInstallationId(e.target.value)
                  if (fieldErrors.installation_id) setFieldErrors((p) => { const n = { ...p }; delete n.installation_id; return n })
                }}
                placeholder="12345678"
              />
              <p className="text-xs text-muted-foreground">
                GitHub App을 조직에 Install한 뒤, 설치 페이지 URL의 마지막 숫자입니다.
                (예: github.com/organizations/my-org/settings/installations/<span className="font-medium">12345678</span>)
              </p>
              {fieldErrors.installation_id && (
                <p className="text-sm text-destructive">{fieldErrors.installation_id}</p>
              )}
            </div>

            {/* Submit */}
            <div className="flex justify-end pt-2">
              <Button type="submit" disabled={saving}>
                {saving && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                {isEdit ? '수정' : '등록'}
              </Button>
            </div>
          </CardContent>
        </Card>
      </form>

      {/* Connection Test — edit mode only */}
      {isEdit && providerId && (
        <Card>
          <CardContent className="pt-6 space-y-4">
            <div className="flex items-center gap-3">
              <Button
                type="button"
                variant="outline"
                disabled={testing}
                onClick={handleTestConnection}
              >
                {testing && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                연결 테스트
              </Button>
            </div>

            {testResult && (
              <div className="space-y-2">
                {testResult.success ? (
                  <div className="rounded-inner border border-success/30 bg-success-bg p-3 space-y-2">
                    <div className="flex items-center gap-2">
                      <CheckCircle2 className="h-4 w-4 text-success" />
                      <Badge className="bg-success text-white">성공</Badge>
                      {testResult.app_name && (
                        <span className="text-sm font-medium text-success">{testResult.app_name}</span>
                      )}
                    </div>
                    {testResult.permissions && Object.keys(testResult.permissions).length > 0 && (
                      <div className="text-sm text-success">
                        <span className="font-medium">권한: </span>
                        {Object.entries(testResult.permissions).map(([key, value]) => (
                          <Badge key={key} variant="outline" className="mr-1 mb-1 border-success/40 text-success">
                            {key}: {value}
                          </Badge>
                        ))}
                      </div>
                    )}
                  </div>
                ) : (
                  <div className="rounded-inner border border-danger-line bg-danger-bg p-3">
                    <div className="flex items-center gap-2">
                      <XCircle className="h-4 w-4 text-danger" />
                      <Badge variant="destructive">실패</Badge>
                      <span className="text-sm text-danger">{testResult.message}</span>
                    </div>
                  </div>
                )}
              </div>
            )}
          </CardContent>
        </Card>
      )}

      {/* Delete — edit mode only */}
      {isEdit && providerId && (
        <>
          <Card>
            <CardContent className="pt-6">
              <div className="flex items-center justify-between">
                <div>
                  <p className="text-sm font-medium text-destructive">이 VCS Provider를 삭제합니다.</p>
                  <p className="text-sm text-muted-foreground">삭제하면 되돌릴 수 없습니다.</p>
                </div>
                <Button
                  type="button"
                  variant="destructive"
                  disabled={deleting}
                  onClick={() => setDeleteDialogOpen(true)}
                >
                  {deleting && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                  <Trash2 className="mr-2 h-4 w-4" />
                  삭제
                </Button>
              </div>
            </CardContent>
          </Card>

          <Dialog open={deleteDialogOpen} onOpenChange={setDeleteDialogOpen}>
            <DialogContent>
              <DialogHeader>
                <DialogTitle>VCS Provider 삭제</DialogTitle>
                <DialogDescription>
                  이 VCS Provider를 정말 삭제하시겠습니까? 이 작업은 되돌릴 수 없습니다.
                </DialogDescription>
              </DialogHeader>
              <DialogFooter>
                <Button variant="outline" onClick={() => setDeleteDialogOpen(false)} disabled={deleting}>
                  취소
                </Button>
                <Button variant="destructive" onClick={handleDelete} disabled={deleting}>
                  {deleting && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                  삭제
                </Button>
              </DialogFooter>
            </DialogContent>
          </Dialog>
        </>
      )}
    </div>
  )
}
