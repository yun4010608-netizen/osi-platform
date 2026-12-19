import { useCallback, useEffect, useState } from 'react'
import { adminApi } from '@/services/admin-api'
import { getApiErrorMessage } from '@/utils/api-error'
import type {
  GlobalBackendSettings,
  GlobalBackendSettingsUpdate,
  S3TestRequest,
  DynamoDBTestRequest,
  ConnectionTestResponse,
  AWSAuthTestRequest,
  AWSIdentityTestResponse,
} from '@/types'

export function useBackendSettings() {
  const [settings, setSettings] = useState<GlobalBackendSettings | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [testingS3, setTestingS3] = useState(false)
  const [testingDynamoDB, setTestingDynamoDB] = useState(false)
  const [testingAWSAuth, setTestingAWSAuth] = useState(false)
  const [awsIdentity, setAwsIdentity] = useState<{ account_id: string; arn: string } | null>(null)

  const fetch = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const { data } = await adminApi.getBackendSettings()
      setSettings(data)
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, '백엔드 설정을 불러올 수 없습니다.'))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { fetch() }, [fetch])

  const save = useCallback(async (data: GlobalBackendSettingsUpdate) => {
    setSaving(true)
    setError(null)
    try {
      const { data: updated } = await adminApi.updateBackendSettings(data)
      setSettings(updated)
      return updated
    } catch (e: unknown) {
      const msg = getApiErrorMessage(e, '백엔드 설정 저장에 실패했습니다.')
      setError(msg)
      throw e
    } finally {
      setSaving(false)
    }
  }, [])

  const testS3 = useCallback(async (data: S3TestRequest): Promise<ConnectionTestResponse> => {
    setTestingS3(true)
    try {
      const { data: result } = await adminApi.testS3Connection(data)
      return result
    } finally {
      setTestingS3(false)
    }
  }, [])

  const testDynamoDB = useCallback(async (data: DynamoDBTestRequest): Promise<ConnectionTestResponse> => {
    setTestingDynamoDB(true)
    try {
      const { data: result } = await adminApi.testDynamoDBConnection(data)
      return result
    } finally {
      setTestingDynamoDB(false)
    }
  }, [])

  const testAWSAuth = useCallback(async (data: AWSAuthTestRequest): Promise<AWSIdentityTestResponse> => {
    setTestingAWSAuth(true)
    setAwsIdentity(null)
    try {
      const { data: result } = await adminApi.testAWSAuth(data)
      if (result.success && result.account_id && result.arn) {
        setAwsIdentity({ account_id: result.account_id, arn: result.arn })
      }
      return result
    } finally {
      setTestingAWSAuth(false)
    }
  }, [])

  return {
    settings,
    loading,
    error,
    saving,
    testingS3,
    testingDynamoDB,
    testingAWSAuth,
    awsIdentity,
    refetch: fetch,
    save,
    testS3,
    testDynamoDB,
    testAWSAuth,
  }
}
