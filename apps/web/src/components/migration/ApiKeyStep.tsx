import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { MigrationStep } from './MigrationStep'
import { migrationApi } from '@/services/migration-api'

interface ApiKeyStepProps {
  apiKey: string
  onApiKeyChange: (key: string) => void
  onValidated: (organizations: string[]) => void
}

export function ApiKeyStep({ apiKey, onApiKeyChange, onValidated }: ApiKeyStepProps) {
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [organizations, setOrganizations] = useState<string[]>([])
  const [validated, setValidated] = useState(false)

  const handleValidate = async () => {
    setLoading(true)
    setError(null)
    try {
      const { data } = await migrationApi.validateKey(apiKey)
      if (!data.valid) {
        setError(data.error || 'API 키가 유효하지 않습니다.')
        return
      }
      setOrganizations(data.organizations)
      setValidated(true)
    } catch {
      setError('API 키 검증에 실패했습니다.')
    } finally {
      setLoading(false)
    }
  }

  const handleNext = (org: string) => {
    onValidated([org, ...organizations.filter(o => o !== org)])
  }

  return (
    <MigrationStep title="API 키 확인" description="Terraform Cloud API 토큰을 넣고 확인하세요. 토큰이 볼 수 있는 조직이 나옵니다.">
      <div className="space-y-4">
        <div className="space-y-2">
          <Label htmlFor="tfc-api-key">TFC API Key</Label>
          <Input
            id="tfc-api-key"
            type="password"
            placeholder="TFC API 토큰을 입력하세요"
            value={apiKey}
            onChange={e => onApiKeyChange(e.target.value)}
            disabled={loading}
          />
        </div>

        <Button onClick={handleValidate} disabled={!apiKey.trim() || loading}>
          {loading ? '검증 중...' : '검증'}
        </Button>

        {error && (
          <div className="rounded-inner border border-danger-line bg-danger-bg p-3 text-sm text-danger" role="alert">
            {error}
          </div>
        )}

        {validated && organizations.length > 0 && (
          <div className="space-y-2">
            <Label>조직 목록</Label>
            <div className="space-y-1">
              {organizations.map(org => (
                <button
                  key={org}
                  type="button"
                  className="w-full text-left rounded-md border p-3 hover:bg-muted/50 cursor-pointer text-sm"
                  data-testid={`org-${org}`}
                  onClick={() => handleNext(org)}
                >
                  {org}
                </button>
              ))}
            </div>
            <p className="text-xs text-muted-foreground">조직을 선택하면 다음 단계로 진행합니다.</p>
          </div>
        )}
      </div>
    </MigrationStep>
  )
}
