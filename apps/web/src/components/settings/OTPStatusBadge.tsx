/* eslint-disable react-refresh/only-export-components */
import { Badge } from '@/components/ui/badge'

interface OTPStatusBadgeProps {
  otpEnabled: boolean
  otpVerified: boolean
}

/** OTP 상태에 따른 Badge 텍스트 반환 (테스트용 export) */
export function getOtpBadgeText(otpEnabled: boolean, otpVerified: boolean): string {
  if (otpEnabled && otpVerified) return '활성'
  if (!otpEnabled && otpVerified) return '비활성'
  return '미설정'
}

/** OTP 상태 Badge 컴포넌트 */
export function OTPStatusBadge({ otpEnabled, otpVerified }: OTPStatusBadgeProps) {
  const text = getOtpBadgeText(otpEnabled, otpVerified)

  if (text === '활성') {
    return (
      <Badge
        variant="default"
        className="bg-success-bg text-success"
      >
        {text}
      </Badge>
    )
  }

  if (text === '비활성') {
    return <Badge variant="secondary">{text}</Badge>
  }

  return <Badge variant="outline">{text}</Badge>
}
