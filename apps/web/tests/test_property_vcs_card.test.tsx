/**
 * Property 13: VCS Provider 카드 필수 정보 표시
 *
 * **Validates: Requirements 8.3**
 *
 * For any VCSProvider data, the card component must render:
 * name, provider_type ("GitHub App"), app_name,
 * installation_id status (설치됨/미설치), and created_at.
 */
import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, cleanup } from '@testing-library/react'
import * as fc from 'fast-check'
import { VCSProviderCard } from '../src/components/settings/VCSProviderCard'
import type { VCSProvider } from '../src/types'

/** Arbitrary for generating valid VCSProvider data with no ambiguous text */
const vcsProviderArb: fc.Arbitrary<VCSProvider> = fc.record({
  id: fc.uuid(),
  name: fc.stringMatching(/^[A-Za-z][A-Za-z0-9_-]{2,20}$/),
  provider_type: fc.constant('github_app'),
  app_id: fc.integer({ min: 1, max: 999999 }),
  app_name: fc.stringMatching(/^[A-Za-z][A-Za-z0-9_-]{2,20}$/),
  installation_id: fc.oneof(fc.constant(null), fc.integer({ min: 1, max: 999999 })),
  created_at: fc
    .date({ min: new Date('2020-01-01'), max: new Date('2030-12-31') })
    .map((d) => d.toISOString()),
  updated_at: fc.oneof(
    fc.constant(null),
    fc.date({ min: new Date('2020-01-01'), max: new Date('2030-12-31') }).map((d) => d.toISOString()),
  ),
  created_by: fc.stringMatching(/^[a-z]{3,10}$/),
})

describe('Property 13: VCS Provider 카드 필수 정보 표시', () => {
  afterEach(() => {
    cleanup()
  })

  it('renders name, provider_type, app_name, installation status, and created_at for any VCSProvider', () => {
    fc.assert(
      fc.property(vcsProviderArb, (provider) => {
        const onClick = vi.fn()
        const { container, unmount } = render(
          <VCSProviderCard provider={provider} onClick={onClick} />,
        )
        const text = container.textContent ?? ''

        // name must be displayed
        expect(text).toContain(provider.name)

        // provider_type displayed as "GitHub App"
        expect(text).toContain('GitHub App')

        // app_name must be displayed
        expect(text).toContain(provider.app_name)

        // installation_id status: 설치됨 or 미설치
        if (provider.installation_id != null) {
          expect(text).toContain('설치됨')
        } else {
          expect(text).toContain('미설치')
        }

        // created_at must be displayed as localized date string
        const expectedDate = new Date(provider.created_at).toLocaleDateString()
        expect(text).toContain(expectedDate)

        unmount()
      }),
      { numRuns: 10 },
    )
  })
})
