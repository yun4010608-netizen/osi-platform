import { describe, it, expect, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'

// Mock token-manager so initializeAuth resolves quickly
vi.mock('../src/services/token-manager', () => ({
  tokenManager: {
    getAccessToken: vi.fn().mockReturnValue(null),
    setAccessToken: vi.fn(),
    clearTokens: vi.fn(),
    waitForToken: vi.fn().mockRejectedValue(new Error('no session')),
    startProactiveRefresh: vi.fn(),
    stopProactiveRefresh: vi.fn(),
    registerRefreshFn: vi.fn(),
    _getIsRefreshing: vi.fn().mockReturnValue(false),
    _getRefreshTimerId: vi.fn().mockReturnValue(null),
  },
}))

import App from '../src/App'

describe('App', () => {
  /** 메인 페이지 렌더링 테스트 */
  it('renders main page', async () => {
    render(<App />)
    await waitFor(() => {
      expect(screen.getByText('OSI Platform')).toBeDefined()
    })
  })
})
