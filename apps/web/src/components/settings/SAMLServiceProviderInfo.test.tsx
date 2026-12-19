import { describe, test, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { SAMLServiceProviderInfo } from './SAMLServiceProviderInfo'

const getSAMLServiceProvider = vi.fn()

vi.mock('@/services/admin-api', () => ({
  adminApi: { getSAMLServiceProvider: (...a: unknown[]) => getSAMLServiceProvider(...a) },
}))

const sp = {
  entity_id: 'https://osi.example.com/api/v1/auth/saml/metadata',
  acs_url: 'https://osi.example.com/api/v1/auth/saml/acs',
  metadata_url: 'https://osi.example.com/api/v1/auth/saml/metadata',
}

describe('SAMLServiceProviderInfo', () => {
  beforeEach(() => {
    getSAMLServiceProvider.mockReset()
  })

  test('서버가 알려 준 SP 값을 보이고 복사한다', async () => {
    getSAMLServiceProvider.mockResolvedValue({ data: sp })
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.assign(navigator, { clipboard: { writeText } })
    render(<SAMLServiceProviderInfo />)
    expect(await screen.findByText(sp.acs_url)).toBeTruthy()
    expect(screen.getAllByText(sp.entity_id)).toHaveLength(2) // Entity ID 와 메타데이터 URL 이 같다
    fireEvent.click(screen.getByRole('button', { name: 'ACS URL (Reply URL) 복사' }))
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(sp.acs_url))
  })

  test('가져오지 못하면 오류를 보인다', async () => {
    getSAMLServiceProvider.mockRejectedValue(new Error('boom'))
    render(<SAMLServiceProviderInfo />)
    expect(await screen.findByText(/boom|서비스 정보를 가져오지 못했습니다/)).toBeTruthy()
  })
})
