import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import type { SAMLConfig } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

interface SAMLConfigFormProps {
  config: SAMLConfig | null
  onSave: (config: SAMLConfig) => Promise<void>
  onDisable: () => Promise<void>
}

/** SAML 설정 폼 */
export function SAMLConfigForm({ config, onSave, onDisable }: SAMLConfigFormProps) {
  const [entityId, setEntityId] = useState(config?.entity_id ?? '')
  const [ssoUrl, setSsoUrl] = useState(config?.sso_url ?? '')
  const [sloUrl, setSloUrl] = useState(config?.slo_url ?? '')
  const [certificate, setCertificate] = useState(config?.certificate ?? '')
  const [nameIdFormat, setNameIdFormat] = useState(config?.name_id_format ?? '')
  const [saving, setSaving] = useState(false)
  const [disabling, setDisabling] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function handleSave(e: React.FormEvent) {
    e.preventDefault()
    if (!entityId.trim() || !ssoUrl.trim() || !certificate.trim()) return
    setSaving(true)
    setError(null)
    try {
      await onSave({
        enabled: true,
        entity_id: entityId.trim(),
        sso_url: ssoUrl.trim(),
        slo_url: sloUrl.trim() || undefined,
        certificate: certificate.trim(),
        name_id_format: nameIdFormat.trim() || undefined,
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
        <Label htmlFor="saml-entity-id">IdP Entity ID (Issuer)</Label>
        <Input
          id="saml-entity-id"
          value={entityId}
          onChange={e => setEntityId(e.target.value)}
          placeholder="https://idp.example.com/entity"
          required
        />
      </div>

      <div className="space-y-2">
        <Label htmlFor="saml-sso-url">IdP SSO URL</Label>
        <Input
          id="saml-sso-url"
          value={ssoUrl}
          onChange={e => setSsoUrl(e.target.value)}
          placeholder="https://idp.example.com/sso"
          required
        />
      </div>

      <div className="space-y-2">
        <Label htmlFor="saml-slo-url">SLO URL (선택)</Label>
        <Input
          id="saml-slo-url"
          value={sloUrl}
          onChange={e => setSloUrl(e.target.value)}
          placeholder="https://idp.example.com/slo"
        />
      </div>

      <div className="space-y-2">
        <Label htmlFor="saml-cert">IdP 서명 인증서 (PEM)</Label>
        <Textarea
          id="saml-cert"
          value={certificate}
          onChange={e => setCertificate(e.target.value)}
          placeholder="-----BEGIN CERTIFICATE-----"
          rows={5}
          required
        />
      </div>

      <div className="space-y-2">
        <Label htmlFor="saml-nameid">Name ID Format (선택)</Label>
        <Input
          id="saml-nameid"
          value={nameIdFormat}
          onChange={e => setNameIdFormat(e.target.value)}
          placeholder="urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"
        />
      </div>

      {error && <p className="text-sm text-destructive">{error}</p>}

      <div className="flex gap-2">
        <Button type="submit" disabled={saving || !entityId.trim() || !ssoUrl.trim() || !certificate.trim()}>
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
