import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import { AuthContext } from '../src/contexts/AuthContext'
import {
  OsiAuthProvider,
  useOsiAuth,
  RequireRole,
  resolveRole,
} from '../src/contexts/OsiAuthContext'
import type { OsiRole, User } from '../src/types'

/** Create a User object matching the /me endpoint response shape */
function makeUser(overrides: Partial<User> & { role: OsiRole }): User {
  return {
    username: 'testuser',
    name: 'Test User',
    email: 'test@example.com',
    must_change_password: false,
    ...overrides,
  }
}

/** Helper: wrap children with both AuthContext and OsiAuthProvider */
function renderWithAuth(
  ui: React.ReactElement,
  opts: { user?: User | null } = {},
) {
  const user = opts.user ?? null
  const authValue = {
    isAuthenticated: !!user,
    isLoading: false,
    user,
    must_change_password: user?.must_change_password ?? false,
    login: async () => ({} as unknown),
    loginWithGoogle: async () => {},
    logout: () => {},
    changePassword: async () => {},
    initializeAuth: async () => {},
  }
  return render(
    <AuthContext.Provider value={authValue}>
      <OsiAuthProvider>{ui}</OsiAuthProvider>
    </AuthContext.Provider>,
  )
}

/** Small component that exposes OSI auth state for assertions */
function AuthDisplay() {
  const { userRole, hasPermission, isAuthenticated } = useOsiAuth()
  return (
    <div>
      <span data-testid="role">{userRole}</span>
      <span data-testid="authenticated">{String(isAuthenticated)}</span>
      <span data-testid="can-manage-users">{String(hasPermission('user:manage'))}</span>
      <span data-testid="can-read-workspace">{String(hasPermission('workspace:read'))}</span>
      <span data-testid="can-create-run">{String(hasPermission('run:create'))}</span>
      <span data-testid="can-delete-workspace">{String(hasPermission('workspace:delete'))}</span>
      <span data-testid="can-create-project">{String(hasPermission('project:create'))}</span>
    </div>
  )
}

describe('resolveRole', () => {
  it('returns viewer for null user', () => {
    expect(resolveRole(null)).toBe('viewer')
  })

  it('returns viewer when role field is missing', () => {
    expect(resolveRole({} as unknown)).toBe('viewer')
  })

  it('returns administrator for administrator role', () => {
    expect(resolveRole(makeUser({ role: 'administrator' }))).toBe('administrator')
  })

  it('returns operator for operator role', () => {
    expect(resolveRole(makeUser({ role: 'operator' }))).toBe('operator')
  })

  it('returns viewer for viewer role', () => {
    expect(resolveRole(makeUser({ role: 'viewer' }))).toBe('viewer')
  })

  it('is case-insensitive', () => {
    expect(resolveRole({ ...makeUser({ role: 'viewer' }), role: 'Administrator' as unknown as string })).toBe('administrator')
  })

  it('falls back to viewer for unknown role', () => {
    expect(resolveRole({ ...makeUser({ role: 'viewer' }), role: 'superadmin' as unknown as string })).toBe('viewer')
  })
})

describe('/me response → role → permission mapping (Validates: Requirements 11.2)', () => {
  it('administrator from /me response grants project:create permission', () => {
    // Simulates /me returning { role: "administrator" } — the exact chain:
    // /me response → AuthContext.user → resolveRole() → ROLE_PERMISSIONS → hasPermission
    const meResponse = makeUser({ role: 'administrator' })
    renderWithAuth(<AuthDisplay />, { user: meResponse })

    expect(screen.getByTestId('role').textContent).toBe('administrator')
    expect(screen.getByTestId('can-create-project').textContent).toBe('true')
  })

  it('operator from /me response does NOT grant project:create permission', () => {
    const meResponse = makeUser({ role: 'operator' })
    renderWithAuth(<AuthDisplay />, { user: meResponse })

    expect(screen.getByTestId('role').textContent).toBe('operator')
    expect(screen.getByTestId('can-create-project').textContent).toBe('false')
  })

  it('viewer from /me response does NOT grant project:create permission', () => {
    const meResponse = makeUser({ role: 'viewer' })
    renderWithAuth(<AuthDisplay />, { user: meResponse })

    expect(screen.getByTestId('role').textContent).toBe('viewer')
    expect(screen.getByTestId('can-create-project').textContent).toBe('false')
  })
})

describe('OsiAuthProvider + useOsiAuth', () => {
  it('provides viewer role for unauthenticated user', () => {
    renderWithAuth(<AuthDisplay />, { user: null })
    expect(screen.getByTestId('role').textContent).toBe('viewer')
    expect(screen.getByTestId('authenticated').textContent).toBe('false')
  })

  it('provides administrator permissions', () => {
    renderWithAuth(<AuthDisplay />, {
      user: makeUser({ role: 'administrator' }),
    })
    expect(screen.getByTestId('role').textContent).toBe('administrator')
    expect(screen.getByTestId('can-manage-users').textContent).toBe('true')
    expect(screen.getByTestId('can-read-workspace').textContent).toBe('true')
    expect(screen.getByTestId('can-delete-workspace').textContent).toBe('true')
  })

  it('provides operator permissions (no user:manage, no workspace:delete)', () => {
    renderWithAuth(<AuthDisplay />, {
      user: makeUser({ role: 'operator' }),
    })
    expect(screen.getByTestId('role').textContent).toBe('operator')
    expect(screen.getByTestId('can-manage-users').textContent).toBe('false')
    expect(screen.getByTestId('can-read-workspace').textContent).toBe('true')
    expect(screen.getByTestId('can-create-run').textContent).toBe('true')
    expect(screen.getByTestId('can-delete-workspace').textContent).toBe('false')
  })

  it('provides viewer permissions (read-only)', () => {
    renderWithAuth(<AuthDisplay />, {
      user: makeUser({ role: 'viewer' }),
    })
    expect(screen.getByTestId('role').textContent).toBe('viewer')
    expect(screen.getByTestId('can-manage-users').textContent).toBe('false')
    expect(screen.getByTestId('can-read-workspace').textContent).toBe('true')
    expect(screen.getByTestId('can-create-run').textContent).toBe('false')
  })
})

describe('RequireRole', () => {
  it('renders children when user has sufficient role', () => {
    renderWithAuth(
      <RequireRole role="viewer">
        <span>visible</span>
      </RequireRole>,
      { user: makeUser({ role: 'administrator' }) },
    )
    expect(screen.getByText('visible')).toBeDefined()
  })

  it('renders children when user has exact role', () => {
    renderWithAuth(
      <RequireRole role="operator">
        <span>op-content</span>
      </RequireRole>,
      { user: makeUser({ role: 'operator' }) },
    )
    expect(screen.getByText('op-content')).toBeDefined()
  })

  it('does not render children when user has insufficient role', () => {
    renderWithAuth(
      <RequireRole role="administrator">
        <span>admin-only</span>
      </RequireRole>,
      { user: makeUser({ role: 'viewer' }) },
    )
    expect(screen.queryByText('admin-only')).toBeNull()
  })

  it('renders fallback when role is insufficient', () => {
    renderWithAuth(
      <RequireRole role="administrator" fallback={<span>no-access</span>}>
        <span>admin-only</span>
      </RequireRole>,
      { user: makeUser({ role: 'viewer' }) },
    )
    expect(screen.queryByText('admin-only')).toBeNull()
    expect(screen.getByText('no-access')).toBeDefined()
  })
})

describe('useOsiAuth outside provider', () => {
  it('throws when used outside OsiAuthProvider', () => {
    function Bad() {
      useOsiAuth()
      return null
    }
    expect(() => render(<Bad />)).toThrow(
      'useOsiAuth must be used within an OsiAuthProvider',
    )
  })
})
