import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import { ApiError, isAbort, setUnauthorizedHandler } from '../lib/api'
import { authApi } from '../lib/endpoints'
import type { Session } from '../lib/types'
import { AuthContext } from './authContextValue'

export type SessionState = { status: 'loading' } | { status: 'anonymous' } | { status: 'authenticated'; session: Session } | { status: 'error'; error: unknown }

export interface AuthContextValue {
  state: SessionState
  login: (email: string, password: string) => Promise<Session>
  register: (email: string, password: string, organizationName: string) => Promise<Session>
  logout: () => Promise<void>
  refresh: () => void
  renameOrganization: (id: string, name: string) => void
}


export function AuthProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<SessionState>({ status: 'loading' })
  const [version, setVersion] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    authApi.me(controller.signal).then(
      (session) => setState({ status: 'authenticated', session }),
      (error: unknown) => {
        if (isAbort(error)) {
          return
        }
        if (error instanceof ApiError && error.status === 401) {
          setState({ status: 'anonymous' })
        } else {
          setState({ status: 'error', error })
        }
      },
    )
    return () => controller.abort()
  }, [version])

  useEffect(() => {
    setUnauthorizedHandler(() => setState({ status: 'anonymous' }))
    return () => setUnauthorizedHandler(null)
  }, [])

  const login = useCallback(async (email: string, password: string) => {
    const session = await authApi.login(email, password)
    setState({ status: 'authenticated', session })
    return session
  }, [])

  const register = useCallback(
    async (email: string, password: string, organizationName: string) => {
      await authApi.register(email, password, organizationName)
      return login(email, password)
    },
    [login],
  )

  const logout = useCallback(async () => {
    try {
      await authApi.logout()
    } finally {
      setState({ status: 'anonymous' })
    }
  }, [])

  const refresh = useCallback(() => {
    setState({ status: 'loading' })
    setVersion((v) => v + 1)
  }, [])

  const renameOrganization = useCallback((id: string, name: string) => {
    setState((prev) =>
      prev.status === 'authenticated'
        ? {
            status: 'authenticated',
            session: { ...prev.session, organizations: prev.session.organizations.map((o) => (o.id === id ? { ...o, name } : o)) },
          }
        : prev,
    )
  }, [])

  const value = useMemo(
    () => ({ state, login, register, logout, refresh, renameOrganization }),
    [state, login, register, logout, refresh, renameOrganization],
  )
  return <AuthContext value={value}>{children}</AuthContext>
}
