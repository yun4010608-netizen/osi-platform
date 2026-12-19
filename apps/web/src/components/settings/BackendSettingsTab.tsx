import { useState, useEffect, type FormEvent } from 'react'
import { AlertCircle, Loader2, CheckCircle2 } from 'lucide-react'
import { Card, CardHeader, CardTitle, CardDescription, CardContent } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { useBackendSettings } from '@/hooks/useBackendSettings'
import { useToast } from '@/hooks/use-toast'
import type { GlobalBackendSettingsUpdate } from '@/types'

const AUTH_MODE_OPTIONS = [
  { value: 'local', label: '로컬 프로파일' },
  { value: 'oidc', label: 'OIDC Provider' },
  { value: 'assume_role', label: 'OIDC + Assume Role' },
] as const

/** 백엔드 설정 탭 컴포넌트 */
export function BackendSettingsTab() {
  const {
    settings, loading, error, saving,
    testingS3, testingDynamoDB, testingAWSAuth, awsIdentity,
    save, testS3, testDynamoDB, testAWSAuth,
  } = useBackendSettings()
  const { toast } = useToast()

  // Form state — initialized from settings when available
  const [authMode, setAuthMode] = useState<'local' | 'oidc' | 'assume_role'>(settings?.auth_mode ?? 'local')
  const [awsProfile, setAwsProfile] = useState(settings?.aws_profile ?? 'default')
  const [oidcRoleArn, setOidcRoleArn] = useState(settings?.oidc_role_arn ?? '')
  const [oidcIssuerUrl, setOidcIssuerUrl] = useState(settings?.oidc_issuer_url ?? '')
  const [assumeRoleArn, setAssumeRoleArn] = useState(settings?.assume_role_arn ?? '')
  const [s3Bucket, setS3Bucket] = useState(settings?.s3_bucket ?? '')
  const [s3Region, setS3Region] = useState(settings?.s3_region ?? '')
  const [s3EndpointUrl, setS3EndpointUrl] = useState(settings?.s3_endpoint_url ?? '')
  const [kmsKeyId, setKmsKeyId] = useState(settings?.kms_key_id ?? '')
  const [dynamodbTable, setDynamodbTable] = useState(settings?.dynamodb_table ?? '')
  const [dynamodbRegion, setDynamodbRegion] = useState(settings?.dynamodb_region ?? '')
  const [validationError, setValidationError] = useState<string | null>(null)

  // Sync form when settings load (after initial async fetch)
  useEffect(() => {
    if (!settings) return
    // eslint-disable-next-line react-hooks/set-state-in-effect -- syncing form state from async-fetched settings is intentional
    setAuthMode(settings.auth_mode)
    setAwsProfile(settings.aws_profile ?? 'default')
    setOidcRoleArn(settings.oidc_role_arn ?? '')
    setOidcIssuerUrl(settings.oidc_issuer_url ?? '')
    setAssumeRoleArn(settings.assume_role_arn ?? '')
    setS3Bucket(settings.s3_bucket)
    setS3Region(settings.s3_region)
    setS3EndpointUrl(settings.s3_endpoint_url ?? '')
    setKmsKeyId(settings.kms_key_id ?? '')
    setDynamodbTable(settings.dynamodb_table)
    setDynamodbRegion(settings.dynamodb_region)
  }, [settings])

  const isBusy = saving || testingS3 || testingDynamoDB || testingAWSAuth

  /** Client-side validation for assume_role mode */
  const validateAssumeRoleFields = (): string | null => {
    if (authMode === 'assume_role') {
      if (!oidcRoleArn.trim()) return 'OIDC Role ARN은 필수입니다.'
      if (!oidcIssuerUrl.trim()) return 'OIDC Issuer URL은 필수입니다.'
      if (!assumeRoleArn.trim()) return 'Assume Role ARN은 필수입니다.'
    }
    return null
  }

  const handleSave = async (e: FormEvent) => {
    e.preventDefault()
    setValidationError(null)

    if (authMode === 'oidc' && !oidcRoleArn.trim()) {
      setValidationError('OIDC 모드에서는 Role ARN이 필수입니다.')
      return
    }

    const assumeRoleError = validateAssumeRoleFields()
    if (assumeRoleError) {
      setValidationError(assumeRoleError)
      return
    }

    const payload: GlobalBackendSettingsUpdate = {
      s3_bucket: s3Bucket,
      s3_region: s3Region,
      s3_endpoint_url: s3EndpointUrl || null,
      kms_key_id: kmsKeyId || null,
      dynamodb_table: dynamodbTable,
      dynamodb_region: dynamodbRegion,
      auth_mode: authMode,
      aws_profile: authMode === 'local' ? (awsProfile || 'default') : null,
      oidc_role_arn: (authMode === 'oidc' || authMode === 'assume_role') ? oidcRoleArn : null,
      oidc_issuer_url: (authMode === 'oidc' || authMode === 'assume_role') ? oidcIssuerUrl : null,
      assume_role_arn: authMode === 'assume_role' ? assumeRoleArn : null,
    }

    try {
      await save(payload)
      toast({ title: '저장 완료', description: '백엔드 설정이 저장되었습니다.' })
    } catch {
      toast({ variant: 'destructive', title: '저장 실패', description: '백엔드 설정 저장에 실패했습니다.' })
    }
  }

  const handleTestAWSAuth = async () => {
    setValidationError(null)

    const assumeRoleError = validateAssumeRoleFields()
    if (assumeRoleError) {
      setValidationError(assumeRoleError)
      return
    }

    const result = await testAWSAuth({
      auth_mode: authMode,
      aws_profile: authMode === 'local' ? (awsProfile || 'default') : null,
      oidc_role_arn: (authMode === 'oidc' || authMode === 'assume_role') ? oidcRoleArn : null,
      oidc_issuer_url: (authMode === 'oidc' || authMode === 'assume_role') ? oidcIssuerUrl : null,
      assume_role_arn: authMode === 'assume_role' ? assumeRoleArn : null,
    })
    toast({
      variant: result.success ? 'default' : 'destructive',
      title: result.success ? 'AWS 인증 성공' : 'AWS 인증 실패',
      description: result.message,
    })
  }

  const handleTestS3 = async () => {
    const result = await testS3({
      s3_bucket: s3Bucket,
      s3_region: s3Region,
      s3_endpoint_url: s3EndpointUrl || undefined,
    })
    toast({
      variant: result.success ? 'default' : 'destructive',
      title: result.success ? 'S3 연결 성공' : 'S3 연결 실패',
      description: result.message,
    })
  }

  const handleTestDynamoDB = async () => {
    const result = await testDynamoDB({
      dynamodb_table: dynamodbTable,
      dynamodb_region: dynamodbRegion,
    })
    toast({
      variant: result.success ? 'default' : 'destructive',
      title: result.success ? 'DynamoDB 연결 성공' : 'DynamoDB 연결 실패',
      description: result.message,
    })
  }

  if (loading) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-48 w-full" />
        <Skeleton className="h-48 w-full" />
        <Skeleton className="h-48 w-full" />
      </div>
    )
  }

  if (error && !settings) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 py-12 text-muted-foreground">
        <AlertCircle className="h-8 w-8" />
        <p className="text-sm">{error}</p>
      </div>
    )
  }

  return (
    <form onSubmit={handleSave} className="space-y-4">
      {/* AWS 인증 섹션 */}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">AWS 인증</CardTitle>
          <CardDescription>플랫폼 서비스의 AWS 인증 방식을 설정합니다.</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="space-y-2">
            <Label>인증 방식</Label>
            <div className="flex gap-4">
              {AUTH_MODE_OPTIONS.map((opt) => (
                <label key={opt.value} className="flex items-center gap-2 cursor-pointer">
                  <input
                    type="radio"
                    name="auth_mode"
                    value={opt.value}
                    checked={authMode === opt.value}
                    onChange={() => { setAuthMode(opt.value); setValidationError(null) }}
                  />
                  <span className="text-sm">{opt.label}</span>
                </label>
              ))}
            </div>
          </div>

          {authMode === 'local' && (
            <div className="space-y-2">
              <Label htmlFor="aws_profile">AWS Profile</Label>
              <Input
                id="aws_profile"
                placeholder="default"
                value={awsProfile}
                onChange={(e) => setAwsProfile(e.target.value)}
              />
            </div>
          )}

          {authMode === 'oidc' && (
            <>
              <div className="space-y-2">
                <Label htmlFor="oidc_role_arn">OIDC Role ARN *</Label>
                <Input
                  id="oidc_role_arn"
                  placeholder="arn:aws:iam::123456789012:role/MyRole"
                  value={oidcRoleArn}
                  onChange={(e) => { setOidcRoleArn(e.target.value); setValidationError(null) }}
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="oidc_issuer_url">OIDC Issuer URL *</Label>
                <Input
                  id="oidc_issuer_url"
                  placeholder="https://oidc.example.com"
                  value={oidcIssuerUrl}
                  onChange={(e) => setOidcIssuerUrl(e.target.value)}
                />
              </div>
            </>
          )}

          {authMode === 'assume_role' && (
            <>
              <div className="space-y-2">
                <Label htmlFor="oidc_role_arn">OIDC Role ARN *</Label>
                <Input
                  id="oidc_role_arn"
                  placeholder="arn:aws:iam::123456789012:role/RootRole"
                  value={oidcRoleArn}
                  onChange={(e) => { setOidcRoleArn(e.target.value); setValidationError(null) }}
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="oidc_issuer_url">OIDC Issuer URL *</Label>
                <Input
                  id="oidc_issuer_url"
                  placeholder="https://oidc.example.com"
                  value={oidcIssuerUrl}
                  onChange={(e) => { setOidcIssuerUrl(e.target.value); setValidationError(null) }}
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="assume_role_arn">Assume Role ARN *</Label>
                <Input
                  id="assume_role_arn"
                  placeholder="arn:aws:iam::987654321098:role/devops_assume_role"
                  value={assumeRoleArn}
                  onChange={(e) => { setAssumeRoleArn(e.target.value); setValidationError(null) }}
                />
              </div>
            </>
          )}

          {validationError && (
            <p className="text-sm text-destructive">{validationError}</p>
          )}

          {awsIdentity && (
            <div className="rounded-md border p-3 bg-muted/50 space-y-1">
              <div className="flex items-center gap-2 text-sm">
                <CheckCircle2 className="h-4 w-4 text-success" />
                <span>Account ID: {awsIdentity.account_id}</span>
              </div>
              <div className="text-sm ml-6">ARN: {awsIdentity.arn}</div>
            </div>
          )}

          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={isBusy}
            onClick={handleTestAWSAuth}
          >
            {testingAWSAuth && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
            연결 테스트
          </Button>
        </CardContent>
      </Card>

      {/* State 저장소(S3) 섹션 */}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">State 저장소 (S3)</CardTitle>
          <CardDescription>Terraform/OpenTofu 상태 파일을 저장할 S3 버킷을 설정합니다.</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="grid grid-cols-2 gap-4">
            <div className="space-y-2">
              <Label htmlFor="s3_bucket">S3 Bucket *</Label>
              <Input
                id="s3_bucket"
                value={s3Bucket}
                onChange={(e) => setS3Bucket(e.target.value)}
                required
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="s3_region">S3 Region *</Label>
              <Input
                id="s3_region"
                value={s3Region}
                onChange={(e) => setS3Region(e.target.value)}
                required
              />
            </div>
          </div>
          <div className="grid grid-cols-2 gap-4">
            <div className="space-y-2">
              <Label htmlFor="s3_endpoint_url">S3 Endpoint URL</Label>
              <Input
                id="s3_endpoint_url"
                placeholder="선택 사항"
                value={s3EndpointUrl}
                onChange={(e) => setS3EndpointUrl(e.target.value)}
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="kms_key_id">KMS Key ID</Label>
              <Input
                id="kms_key_id"
                placeholder="선택 사항"
                value={kmsKeyId}
                onChange={(e) => setKmsKeyId(e.target.value)}
              />
            </div>
          </div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={isBusy}
            onClick={handleTestS3}
          >
            {testingS3 && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
            연결 테스트
          </Button>
        </CardContent>
      </Card>

      {/* DynamoDB Lock Table 섹션 */}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">DynamoDB Lock Table</CardTitle>
          <CardDescription>상태 파일 잠금을 관리할 DynamoDB 테이블을 설정합니다.</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="grid grid-cols-2 gap-4">
            <div className="space-y-2">
              <Label htmlFor="dynamodb_table">DynamoDB Table *</Label>
              <Input
                id="dynamodb_table"
                value={dynamodbTable}
                onChange={(e) => setDynamodbTable(e.target.value)}
                required
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="dynamodb_region">DynamoDB Region *</Label>
              <Input
                id="dynamodb_region"
                value={dynamodbRegion}
                onChange={(e) => setDynamodbRegion(e.target.value)}
                required
              />
            </div>
          </div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={isBusy}
            onClick={handleTestDynamoDB}
          >
            {testingDynamoDB && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
            연결 테스트
          </Button>
        </CardContent>
      </Card>

      {/* 저장 버튼 */}
      <div className="flex justify-end">
        <Button type="submit" disabled={isBusy}>
          {saving && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
          저장
        </Button>
      </div>
    </form>
  )
}
