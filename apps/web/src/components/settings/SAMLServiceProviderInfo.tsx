import { useEffect, useState } from 'react'
import { Check, Copy } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { adminApi } from '@/services/admin-api'
import type { SAMLServiceProvider } from '@/types'
import { getApiErrorMessage } from '@/utils/api-error'

function CopyRow({ label, value }: { label: string; value: string }) {
  const [copied, setCopied] = useState(false)

  async function handleCopy() {
    await navigator.clipboard.writeText(value)
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  return (
    <div className="space-y-1">
      <p className="text-xs font-medium text-muted-foreground">{label}</p>
      <div className="flex items-center gap-2 rounded-md border bg-muted/50 px-3 py-2">
        <code className="flex-1 break-all font-mono text-sm">{value}</code>
        <Button type="button" size="sm" variant="ghost" onClick={handleCopy} aria-label={`${label} 복사`}>
          {copied ? <Check className="h-4 w-4 text-green-600" /> : <Copy className="h-4 w-4" />}
        </Button>
      </div>
    </div>
  )
}

/** IdP(Okta, Entra ID, Keycloak 등) 관리 화면에 등록할 이 서비스의 값 */
export function SAMLServiceProviderInfo() {
  const [sp, setSp] = useState<SAMLServiceProvider | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    adminApi.getSAMLServiceProvider()
      .then(({ data }) => setSp(data))
      .catch((err: unknown) => setError(getApiErrorMessage(err, '서비스 정보를 가져오지 못했습니다.')))
  }, [])

  if (error) return <p className="mb-4 text-sm text-destructive">{error}</p>
  if (!sp) return null

  return (
    <div className="mb-6 space-y-3 rounded-md border p-4">
      <div>
        <p className="text-sm font-medium">IdP에 등록할 값</p>
        <p className="text-xs text-muted-foreground">
          IdP에 이 서비스를 앱으로 등록할 때 넣습니다. 메타데이터 URL을 받는 IdP는 그 주소 하나면 됩니다.
          아래 IdP 값(Entity ID, SSO URL, 인증서)은 IdP가 보여 주는 것을 넣습니다.
        </p>
      </div>
      <CopyRow label="SP Entity ID (Audience)" value={sp.entity_id} />
      <CopyRow label="ACS URL (Reply URL)" value={sp.acs_url} />
      <CopyRow label="메타데이터 URL" value={sp.metadata_url} />
    </div>
  )
}
