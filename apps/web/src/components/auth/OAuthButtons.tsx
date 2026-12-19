import { useEffect, useState } from 'react'
import { KeyRound } from 'lucide-react'
import { authApi } from '@/services/auth-api'
import api from '@/services/api'
import { Button } from '@/components/ui/button'
import type { AuthProvider } from '@/types'

interface OAuthButtonsProps {
  providers?: AuthProvider[]
}

/** 외부 계정으로 로그인 (Google 등). 누르면 제공자 로그인 화면으로 넘어간다. */
export function OAuthButtons({ providers: externalProviders }: OAuthButtonsProps) {
  const [internalProviders, setInternalProviders] = useState<AuthProvider[]>([])
  const [loading, setLoading] = useState<string | null>(null)

  useEffect(() => {
    if (externalProviders) return
    authApi
      .getProviders()
      .then(({ data }) => setInternalProviders(data.providers))
      .catch(() => {})
  }, [externalProviders])

  const providers = externalProviders ?? internalProviders

  if (providers.length === 0) return null

  const handleOAuthLogin = async (providerName: string) => {
    setLoading(providerName)
    try {
      const { data } = await api.get(`/v1/auth/${providerName}/login`)
      if (data.authorization_url) {
        // eslint-disable-next-line react-hooks/immutability
        window.location.href = data.authorization_url
      }
    } catch {
      setLoading(null)
    }
  }

  return (
    <div className="flex flex-col gap-2.5">
      {providers.map((provider) => (
        <Button
          key={provider.name}
          variant="outline"
          className="h-[46px] gap-2.5"
          disabled={loading === provider.name}
          onClick={() => handleOAuthLogin(provider.name)}
        >
          {provider.name === 'google' ? (
            <span
              aria-hidden="true"
              className="flex h-5 w-5 items-center justify-center rounded-full border-[1.5px] border-ink-2 text-xs font-bold dark:border-muted-foreground"
            >
              G
            </span>
          ) : (
            <KeyRound className="h-[18px] w-[18px]" strokeWidth={1.8} aria-hidden="true" />
          )}
          <span>{loading === provider.name ? '리다이렉트 중...' : `${provider.display_name} 계정으로 계속`}</span>
        </Button>
      ))}
    </div>
  )
}
