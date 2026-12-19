import { QRCodeSVG } from 'qrcode.react'

interface OtpSetupInfoProps {
  secret: string
  /** otpauth:// 주소 (QR 로 보여 준다) */
  qrData?: string
}

/** 로그인 중 첫 2단계 인증 등록: 시크릿 키 · QR 코드 */
export function OtpSetupInfo({ secret, qrData }: OtpSetupInfoProps) {
  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-col gap-1.5">
        <h1 className="text-[28px] font-semibold tracking-[-0.02em]">2단계 인증 설정</h1>
        <p className="text-muted-foreground">인증 앱(Google Authenticator 등)에 아래 키를 등록하세요.</p>
      </div>
      <div className="rounded-inner border bg-background p-3 text-center">
        <p className="mb-1 text-xs text-muted-foreground">시크릿 키</p>
        <code className="select-all break-all font-mono text-sm">{secret}</code>
      </div>
      {qrData && (
        <div className="text-center">
          <p className="mb-2 text-xs text-muted-foreground">또는 QR 코드를 스캔하세요</p>
          {/* 브라우저 안에서 그린다. otpauth 주소에는 TOTP 시크릿이 들어 있어 외부 QR 서비스로 보내지 않는다. */}
          <QRCodeSVG
            value={qrData}
            size={200}
            marginSize={2}
            title="OTP QR Code"
            role="img"
            aria-label="OTP QR Code"
            className="mx-auto rounded-lg border bg-white"
          />
        </div>
      )}
      <p className="text-[13px] text-muted-foreground">등록 후 인증 앱에 표시된 6자리 코드를 입력하세요.</p>
    </div>
  )
}
