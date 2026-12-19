/**
 * 정책 목록: 적용 수준 · 범위 · 비활성 표시, 누르면 편집으로
 */
import { describe, it, expect, vi } from 'vitest'
import { fireEvent, render, screen, within } from '@testing-library/react'

vi.mock('@/hooks/usePolicies', () => ({
  usePolicies: () => ({
    policies: [
      { id: 'p1', name: 'no-public-ingress', description: '0.0.0.0/0 인바운드 금지', enforcement_level: 'mandatory', scope: 'organization', enabled: true },
      { id: 'p2', name: 'restrict-instance-types', description: '', enforcement_level: 'advisory', scope: 'project', enabled: false },
    ],
    loading: false,
    error: null,
    refetch: vi.fn(),
  }),
}))
vi.mock('../src/components/settings/PolicyForm', () => ({
  PolicyForm: ({ policyId }: { policyId?: string }) => <div>편집: {policyId ?? '새 정책'}</div>,
}))

import { PolicyTab } from '../src/components/settings/PolicyTab'

describe('PolicyTab', () => {
  it('lists policies with enforcement, scope and disabled state', () => {
    render(<PolicyTab />)
    const rows = within(screen.getByRole('region', { name: /등록된 정책/ })).getAllByRole('listitem')
    expect(rows[0].textContent).toContain('필수 — 위반 시 차단')
    expect(rows[0].textContent).toContain('조직 전체')
    expect(rows[1].textContent).toContain('권고 — 경고만')
    expect(rows[1].textContent).toContain('비활성')
  })

  it('opens the editor for a policy and for a new one', () => {
    const { unmount } = render(<PolicyTab />)
    fireEvent.click(screen.getByRole('button', { name: /no-public-ingress/ }))
    expect(screen.getByText('편집: p1')).toBeDefined()
    unmount()
    render(<PolicyTab />)
    fireEvent.click(screen.getByRole('button', { name: /정책 생성/ }))
    expect(screen.getByText('편집: 새 정책')).toBeDefined()
  })
})
