import type { ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router'
import { Alert } from '../components/Alert'
import { Button } from '../components/Button'
import { LoadingBlock } from '../components/Spinner'
import { errorMessage } from '../lib/api'
import { useAuth } from './useAuth'

export function RequireAuth({ children }: { children: ReactNode }) {
  const { state, refresh } = useAuth()
  const location = useLocation()

  if (state.status === 'loading') {
    return <LoadingBlock label="Loading your session…" />
  }
  if (state.status === 'error') {
    return (
      <div className="mx-auto max-w-md px-6 py-24">
        <Alert tone="error">
          <p className="font-medium">Could not load your session</p>
          <p className="mt-1">{errorMessage(state.error)}</p>
          <Button variant="secondary" size="sm" className="mt-3" onClick={refresh}>
            Try again
          </Button>
        </Alert>
      </div>
    )
  }
  if (state.status === 'anonymous') {
    return <Navigate to="/login" replace state={{ from: location.pathname + location.search }} />
  }
  return children
}

function redirectTarget(state: unknown): string {
  if (typeof state === 'object' && state !== null && 'from' in state && typeof state.from === 'string' && state.from.startsWith('/') && !state.from.startsWith('//')) {
    return state.from
  }
  return '/'
}

export function RedirectIfAuthenticated({ children }: { children: ReactNode }) {
  const { state } = useAuth()
  const location = useLocation()
  if (state.status === 'loading') {
    return <LoadingBlock />
  }
  if (state.status === 'authenticated') {
    return <Navigate to={redirectTarget(location.state)} replace />
  }
  return children
}
