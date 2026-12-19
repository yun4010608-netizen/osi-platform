import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import type { GoogleOAuthConfig } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

interface GoogleOAuthFormProps {
  config: GoogleOAuthConfig | null
  onSave: (config: GoogleOAuthConfig) => Promise<void>
  onDisable: () => Promise<void>
}

/** Google OAuth 설정 폼 */
export function GoogleOAuthForm({ config, onSave, onDisable }: GoogleOAuthFormProps) {
  const [clientId, setClientId] = useState(config?.client_id ?? '')
  const [clientSecret, setClientSecret] = useState(config?.client_secret ?? '')
  const [allowedDomains, setAllowedDomains] = useState(
    config?.allowed_domains?.join(', ') ?? '',
  )
  const [saving, setSaving] = useState(false)
  const [disabling, setDisabling] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function handleSave(e: React.FormEvent) {
    e.preventDefault()
    if (!clientId.trim() || !clientSecret.trim()) return
    setSaving(true)
    setError(null)
    try {
      await onSave({
        enabled: true,
        client_id: clientId.trim(),
        client_secret: clientSecret.trim(),
        allowed_domains: allowedDomains
          .split(',')
          .map(d => d.trim())
          .filter(Boolean),
      })
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '저장에 실패했습니다.'))
    } finally {
      setSaving(false)
    }
  }

  async function handleDisable() {
    setDisabling(true)
    setError(null)
    try {
      await onDisable()
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '비활성화에 실패했습니다.'))
    } finally {
      setDisabling(false)
    }
  }

  return (
    <form onSubmit={handleSave} className="space-y-4">
      <div className="space-y-2">
        <Label htmlFor="google-client-id">Client ID</Label>
        <Input
          id="google-client-id"
          value={clientId}
          onChange={e => setClientId(e.target.value)}
          placeholder="Google OAuth Client ID"
          required
        />
      </div>

      <div className="space-y-2">
        <Label htmlFor="google-client-secret">Client Secret</Label>
        <Input
          id="google-client-secret"
          type="password"
          value={clientSecret}
          onChange={e => setClientSecret(e.target.value)}
          placeholder="Google OAuth Client Secret"
          required
        />
      </div>

      <div className="space-y-2">
        <Label htmlFor="google-domains">허용 도메인 (쉼표 구분)</Label>
        <Input
          id="google-domains"
          value={allowedDomains}
          onChange={e => setAllowedDomains(e.target.value)}
          placeholder="example.com, company.co.kr"
        />
      </div>

      {error && <p className="text-sm text-destructive">{error}</p>}

      <div className="flex gap-2">
        <Button type="submit" disabled={saving || !clientId.trim() || !clientSecret.trim()}>
          {saving ? '저장 중...' : '저장'}
        </Button>
        {config?.enabled && (
          <Button type="button" variant="outline" onClick={handleDisable} disabled={disabling}>
            {disabling ? '비활성화 중...' : '비활성화'}
          </Button>
        )}
      </div>
    </form>
  )
}
