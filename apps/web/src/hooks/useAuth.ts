import { useContext } from 'react'
import { AuthContext, type AuthState } from '@/contexts/AuthContext'

/** 인증 컨텍스트 훅 */
export function useAuth(): AuthState {
  const context = useContext(AuthContext)
  if (!context) {
    throw new Error('useAuth는 AuthProvider 내에서 사용해야 합니다')
  }
  return context
}
