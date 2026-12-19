import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { tokenManager } from '@/services/token-manager'

describe('TokenManager', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    tokenManager.clearTokens()
  })

  afterEach(() => {
    tokenManager.clearTokens()
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  describe('getAccessToken / setAccessToken', () => {
    it('returns null when no token is set', () => {
      expect(tokenManager.getAccessToken()).toBeNull()
    })

    it('stores and retrieves the access token', () => {
      tokenManager.setAccessToken('test-token', 300)
      expect(tokenManager.getAccessToken()).toBe('test-token')
    })

    it('overwrites previous token', () => {
      tokenManager.setAccessToken('first', 300)
      tokenManager.setAccessToken('second', 600)
      expect(tokenManager.getAccessToken()).toBe('second')
    })
  })

  describe('clearTokens', () => {
    it('clears the access token', () => {
      tokenManager.setAccessToken('tok', 300)
      tokenManager.clearTokens()
      expect(tokenManager.getAccessToken()).toBeNull()
    })

    it('clears the proactive refresh timer', () => {
      tokenManager.setAccessToken('tok', 300)
      expect(tokenManager._getRefreshTimerId()).not.toBeNull()
      tokenManager.clearTokens()
      expect(tokenManager._getRefreshTimerId()).toBeNull()
    })

    it('resets isRefreshing flag', () => {
      tokenManager.clearTokens()
      expect(tokenManager._getIsRefreshing()).toBe(false)
    })
  })

  describe('startProactiveRefresh / stopProactiveRefresh', () => {
    it('setAccessToken schedules a timer', () => {
      tokenManager.setAccessToken('tok', 120)
      expect(tokenManager._getRefreshTimerId()).not.toBeNull()
    })

    it('stopProactiveRefresh clears the timer', () => {
      tokenManager.setAccessToken('tok', 120)
      tokenManager.stopProactiveRefresh()
      expect(tokenManager._getRefreshTimerId()).toBeNull()
    })

    it('schedules refresh at (expiresIn - 30) seconds', () => {
      const mockRefresh = vi.fn().mockResolvedValue({
        access_token: 'new-tok',
        expires_in: 300,
      })
      tokenManager.registerRefreshFn(mockRefresh)
      tokenManager.setAccessToken('tok', 90)

      // Should fire at (90 - 30) * 1000 = 60000ms
      vi.advanceTimersByTime(59999)
      expect(mockRefresh).not.toHaveBeenCalled()

      vi.advanceTimersByTime(1)
      expect(mockRefresh).toHaveBeenCalledOnce()
    })

    it('fires immediately when expiresIn <= 30', () => {
      const mockRefresh = vi.fn().mockResolvedValue({
        access_token: 'new-tok',
        expires_in: 300,
      })
      tokenManager.registerRefreshFn(mockRefresh)
      tokenManager.setAccessToken('tok', 20)

      // delay = max((20 - 30) * 1000, 0) = 0 → fires on next tick
      vi.advanceTimersByTime(0)
      expect(mockRefresh).toHaveBeenCalledOnce()
    })
  })

  describe('waitForToken', () => {
    it('resolves immediately if token exists and not refreshing', async () => {
      tokenManager.setAccessToken('existing', 300)
      const token = await tokenManager.waitForToken()
      expect(token).toBe('existing')
    })

    it('triggers refresh when no token exists', async () => {
      const mockRefresh = vi.fn().mockResolvedValue({
        access_token: 'refreshed',
        expires_in: 300,
      })
      tokenManager.registerRefreshFn(mockRefresh)

      const tokenPromise = tokenManager.waitForToken()
      // Flush only the microtask queue so the async refresh resolves
      await vi.advanceTimersByTimeAsync(0)
      const token = await tokenPromise
      expect(token).toBe('refreshed')
      expect(mockRefresh).toHaveBeenCalledOnce()
    })
  })

  describe('duplicate refresh prevention', () => {
    it('only runs one refresh at a time', async () => {
      let resolveRefresh!: (v: { access_token: string; expires_in: number }) => void
      const mockRefresh = vi.fn().mockImplementation(
        () =>
          new Promise((resolve) => {
            resolveRefresh = resolve
          }),
      )
      tokenManager.registerRefreshFn(mockRefresh)

      const p1 = tokenManager.waitForToken()
      const p2 = tokenManager.waitForToken()

      expect(mockRefresh).toHaveBeenCalledOnce()
      expect(tokenManager._getIsRefreshing()).toBe(true)

      resolveRefresh({ access_token: 'shared', expires_in: 300 })
      await vi.runAllTimersAsync()

      expect(await p1).toBe('shared')
      expect(await p2).toBe('shared')
    })
  })

  describe('refresh failure', () => {
    it('clears tokens on refresh failure', async () => {
      // Use a deferred pattern that doesn't trigger Node's unhandled rejection warning
      const mockRefresh = vi.fn().mockImplementation(
        () => Promise.reject(new Error('refresh failed'))
      )
      tokenManager.registerRefreshFn(mockRefresh)

      // waitForToken triggers a refresh. We immediately await the rejection.
      await expect(tokenManager.waitForToken()).rejects.toThrow('refresh failed')
      expect(tokenManager.getAccessToken()).toBeNull()
      expect(tokenManager._getIsRefreshing()).toBe(false)
    })
  })

  describe('proactive refresh failure is handled', () => {
    it('does not leave unhandled rejections when timer-triggered refresh fails', async () => {
      let rejectFn!: (err: Error) => void
      const mockRefresh = vi.fn().mockImplementation(
        () => new Promise((_resolve, reject) => { rejectFn = reject })
      )
      tokenManager.registerRefreshFn(mockRefresh)

      // Set token with expiresIn=60 → timer fires at (60-30)*1000 = 30000ms
      tokenManager.setAccessToken('tok1', 60)
      expect(tokenManager.getAccessToken()).toBe('tok1')

      // Advance to trigger the proactive refresh
      vi.advanceTimersByTime(30000)
      expect(mockRefresh).toHaveBeenCalledOnce()

      // Reject the refresh
      rejectFn(new Error('network error'))
      await vi.advanceTimersByTimeAsync(0)

      // Token should be cleared after failed refresh
      expect(tokenManager.getAccessToken()).toBeNull()
    })
  })

  describe('does not use localStorage or sessionStorage', () => {
    it('never writes to localStorage', () => {
      const setItemSpy = vi.spyOn(Storage.prototype, 'setItem')
      tokenManager.setAccessToken('secret', 300)
      tokenManager.getAccessToken()
      tokenManager.clearTokens()
      expect(setItemSpy).not.toHaveBeenCalled()
    })

    it('never writes to sessionStorage', () => {
      const setItemSpy = vi.spyOn(Storage.prototype, 'setItem')
      tokenManager.setAccessToken('secret', 300)
      tokenManager.getAccessToken()
      tokenManager.clearTokens()
      expect(setItemSpy).not.toHaveBeenCalled()
    })
  })
})
