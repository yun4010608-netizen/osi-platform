import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { OtpSetupInfo } from '@/components/auth/OtpSetupInfo'

/**
 * 2단계 인증 QR 은 브라우저 안에서 그린다. otpauth 주소에는 TOTP 시크릿이 들어 있어
 * 외부 QR 서비스(api.qrserver.com)로 보내면 시크릿이 밖으로 나간다.
 */
describe('OtpSetupInfo QR', () => {
  const uri = 'otpauth://totp/OSI%20Platform:yun@example.com?secret=JBSWY3DPEHPK3PXP&issuer=OSI%20Platform'

  it('QR 을 SVG 로 직접 그리고 외부 이미지를 쓰지 않는다', () => {
    const { container } = render(<OtpSetupInfo secret="JBSWY3DPEHPK3PXP" qrData={uri} />)

    expect(screen.getByRole('img', { name: 'OTP QR Code' }).tagName.toLowerCase()).toBe('svg')
    expect(container.querySelectorAll('img')).toHaveLength(0)
    expect(container.innerHTML).not.toContain('JBSWY3DPEHPK3PXP&issuer')
  })

  it('QR 데이터가 없으면 키만 보여 준다', () => {
    render(<OtpSetupInfo secret="JBSWY3DPEHPK3PXP" />)
    expect(screen.queryByRole('img', { name: 'OTP QR Code' })).toBeNull()
    expect(screen.getByText('JBSWY3DPEHPK3PXP')).toBeTruthy()
  })
})

describe('외부 QR 서비스 금지', () => {
  it('src 어디에도 외부 QR 생성 주소가 없다', () => {
    const offenders: string[] = []
    const walk = (dir: string) => {
      for (const name of readdirSync(dir)) {
        const path = join(dir, name)
        if (statSync(path).isDirectory()) walk(path)
        else if (/\.(ts|tsx)$/.test(name) && /qrserver\.com|create-qr-code|chart\.googleapis\.com/.test(readFileSync(path, 'utf8'))) offenders.push(path)
      }
    }
    walk(join(__dirname, '..', 'src'))
    expect(offenders).toEqual([])
  })
})
