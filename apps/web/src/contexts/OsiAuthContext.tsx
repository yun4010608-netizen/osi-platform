/* eslint-disable react-refresh/only-export-components */
import { createContext, useContext, useMemo, type ReactNode } from 'react'
import { useAuth } from '@/hooks/useAuth'
import type { OsiRole, OsiPermission, User } from '@/types'

/** Role-to-permissions mapping per the RBAC matrix in the design doc */
const ROLE_PERMISSIONS: Record<OsiRole, readonly OsiPermission[]> = {
  administrator: [
    'workspace:create', 'workspace:read', 'workspace:update', 'workspace:delete',
    'run:create', 'run:read', 'run:approve', 'run:cancel',
    'secret:create', 'secret:read', 'secret:delete',
    'project:create', 'project:read', 'project:update', 'project:delete', 'project:manage_teams', 'project:manage_variables',
    'org:read', 'org:update', 'org:manage_members',
    'lock:force_unlock', 'user:manage', 'workspace:manage_approvals',
  ],
  operator: [
    'workspace:read',
    'run:create', 'run:read', 'run:approve',
    'secret:read',
    'project:read',
    'org:read',
  ],
  viewer: [
    'workspace:read',
    'run:read',
    'secret:read',
    'project:read',
    'org:read',
  ],
} as const

/** Resolve an OsiRole from the User object coming from AuthContext */
export function resolveRole(user: User | null): OsiRole {
  if (!user) return 'viewer'
  const raw = (user.role ?? 'viewer').toLowerCase()
  if (raw === 'administrator' || raw === 'operator' || raw === 'viewer') {
    return raw
  }
  return 'viewer'
}

interface OsiAuthContextType {
  /** Current OSI platform role */
  userRole: OsiRole
  /** Check whether the current user holds a specific permission */
  hasPermission: (permission: OsiPermission) => boolean
  /** Whether the user is authenticated at all */
  isAuthenticated: boolean
}

const OsiAuthContext = createContext<OsiAuthContextType | null>(null)

/** Provider that wraps the existing AuthContext and adds OSI RBAC */
export function OsiAuthProvider({ children }: { children: ReactNode }) {
  const { isAuthenticated, user } = useAuth()

  const userRole = useMemo(() => resolveRole(user), [user])

  const hasPermission = useMemo(() => {
    const permissions = ROLE_PERMISSIONS[userRole]
    const permSet = new Set<OsiPermission>(permissions)
    return (permission: OsiPermission) => permSet.has(permission)
  }, [userRole])

  const value = useMemo<OsiAuthContextType>(
    () => ({ userRole, hasPermission, isAuthenticated }),
    [userRole, hasPermission, isAuthenticated],
  )

  return (
    <OsiAuthContext.Provider value={value}>
      {children}
    </OsiAuthContext.Provider>
  )
}

/** Hook to access OSI auth context */
export function useOsiAuth(): OsiAuthContextType {
  const ctx = useContext(OsiAuthContext)
  if (!ctx) {
    throw new Error('useOsiAuth must be used within an OsiAuthProvider')
  }
  return ctx
}

/** Conditional rendering component — only renders children when user has the required role */
export function RequireRole({
  role,
  fallback = null,
  children,
}: {
  role: OsiRole
  fallback?: ReactNode
  children: ReactNode
}) {
  const { userRole } = useOsiAuth()

  // Role hierarchy: administrator > operator > viewer
  const ROLE_LEVEL: Record<OsiRole, number> = {
    administrator: 3,
    operator: 2,
    viewer: 1,
  }

  if (ROLE_LEVEL[userRole] >= ROLE_LEVEL[role]) {
    return <>{children}</>
  }

  return <>{fallback}</>
}
