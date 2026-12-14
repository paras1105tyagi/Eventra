import { use } from 'react'
import type { Session } from '../lib/types'
import type { AuthContextValue } from './AuthContext'
import { AuthContext } from './authContextValue'

export function useAuth(): AuthContextValue {
  const value = use(AuthContext)
  if (!value) {
    throw new Error('useAuth must be used inside AuthProvider')
  }
  return value
}

export function useSession(): Session {
  const { state } = useAuth()
  if (state.status !== 'authenticated') {
    throw new Error('useSession must be used on an authenticated route')
  }
  return state.session
}
