/**
 * 2단계 인증 입력: 숫자만 6자리 · 다 채워야 확인 · 복구 코드 · 잠금 안내 · 다른 계정
 */
import { describe, it, expect, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { OTPLoginStep } from '../src/components/auth/OTPLoginStep'

describe('OTPLoginStep', () => {
  it('keeps digits only and enables 확인 at six digits', () => {
    const onSubmit = vi.fn()
    render(<OTPLoginStep loading={false} error="" onSubmit={onSubmit} />)
    const input = screen.getByLabelText('OTP 인증 코드') as HTMLInputElement
    const submit = screen.getByRole('button', { name: '확인' }) as HTMLButtonElement

    fireEvent.change(input, { target: { value: '12a34' } })
    expect(input.value).toBe('1234')
    expect(submit.disabled).toBe(true)

    fireEvent.change(input, { target: { value: '1234567' } })
    expect(input.value).toBe('123456')
    expect(submit.disabled).toBe(false)
    fireEvent.click(submit)
    expect(onSubmit).toHaveBeenCalledWith('123456')
  })

  it('switches to a recovery code', () => {
    const onSubmit = vi.fn()
    render(<OTPLoginStep loading={false} error="" onSubmit={onSubmit} />)
    fireEvent.click(screen.getByRole('button', { name: '복구 코드로 로그인' }))
    const input = screen.getByLabelText('복구 코드')
    fireEvent.change(input, { target: { value: 'abcd-efgh' } })
    fireEvent.click(screen.getByRole('button', { name: '확인' }))
    expect(onSubmit).toHaveBeenCalledWith('abcd-efgh')
    expect(screen.getByRole('button', { name: '인증 앱 코드로 로그인' })).toBeDefined()
  })

  it('shows the lock countdown instead of the error', () => {
    render(<OTPLoginStep loading={false} error="잠김" onSubmit={vi.fn()} lockSeconds={30} />)
    expect(screen.getByRole('alert').textContent).toContain('30초 후 재시도하세요')
    expect((screen.getByLabelText('OTP 인증 코드') as HTMLInputElement).disabled).toBe(true)
  })

  it('shows the error and offers going back to another account', () => {
    const onBack = vi.fn()
    render(<OTPLoginStep loading={false} error="유효하지 않은 OTP 코드입니다." onSubmit={vi.fn()} onBack={onBack} />)
    expect(screen.getByRole('alert').textContent).toBe('유효하지 않은 OTP 코드입니다.')
    expect(screen.getByRole('heading', { name: '2단계 인증' })).toBeDefined()
    fireEvent.click(screen.getByRole('button', { name: '다른 계정' }))
    expect(onBack).toHaveBeenCalled()
  })

  it('can hide its heading for the setup screen', () => {
    render(<OTPLoginStep loading={false} error="" onSubmit={vi.fn()} showHeading={false} />)
    expect(screen.queryByRole('heading', { name: '2단계 인증' })).toBeNull()
    expect(screen.queryByRole('button', { name: '다른 계정' })).toBeNull()
  })
})
