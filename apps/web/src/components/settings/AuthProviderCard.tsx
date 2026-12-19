import type { ReactNode } from 'react'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'

interface AuthProviderCardProps {
  title: string
  description: string
  enabled: boolean
  children: ReactNode
}

/** 인증 프로바이더 카드 */
export function AuthProviderCard({ title, description, enabled, children }: AuthProviderCardProps) {
  return (
    <Card>
      <CardHeader>
        <div className="flex items-center justify-between">
          <CardTitle className="text-base">{title}</CardTitle>
          <Badge variant={enabled ? 'default' : 'secondary'}>
            {enabled ? '사용 중' : '꺼짐'}
          </Badge>
        </div>
        <CardDescription>{description}</CardDescription>
      </CardHeader>
      <CardContent>{children}</CardContent>
    </Card>
  )
}
