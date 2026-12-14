import { Navigate } from 'react-router'
import { useSession } from '../auth/useAuth'
import { EmptyState } from '../components/EmptyState'

export function Home() {
  const session = useSession()
  const first = session.organizations[0]
  if (!first) {
    return <EmptyState title="No organizations" description="Your account is not a member of any organization yet." />
  }
  return <Navigate to={`/orgs/${first.id}`} replace />
}
