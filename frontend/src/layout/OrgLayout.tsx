import { NavLink, Outlet, useNavigate, useParams } from 'react-router'
import { useState } from 'react'
import { OrgContext } from '../auth/OrgContext'
import { useAuth, useSession } from '../auth/useAuth'
import { Badge } from '../components/Badge'
import { Button } from '../components/Button'
import { Logo } from '../components/Logo'
import { NotFound } from '../pages/NotFound'

const navItems = [
  { to: '', label: 'Overview', end: true },
  { to: '/events', label: 'Events', end: false },
  { to: '/workflows', label: 'Workflows', end: false },
  { to: '/executions', label: 'Executions', end: false },
  { to: '/api-keys', label: 'API keys', end: false },
]

export function OrgLayout() {
  const { orgId } = useParams()
  const session = useSession()
  const { logout } = useAuth()
  const navigate = useNavigate()
  const [loggingOut, setLoggingOut] = useState(false)
  const org = session.organizations.find((o) => o.id === orgId)

  if (!org) {
    return <NotFound />
  }

  const signOut = () => {
    setLoggingOut(true)
    logout().finally(() => navigate('/login', { replace: true }))
  }

  return (
    <OrgContext value={org}>
      <div className="min-h-screen bg-slate-50 md:flex">
        <aside className="border-b border-slate-200 bg-white md:fixed md:inset-y-0 md:flex md:w-60 md:flex-col md:border-r md:border-b-0">
          <div className="flex h-14 items-center px-5">
            <Logo className="text-slate-900" />
          </div>

          <div className="px-3 pb-3">
            <label htmlFor="org-switcher" className="sr-only">
              Organization
            </label>
            <select
              id="org-switcher"
              value={org.id}
              onChange={(event) => navigate(`/orgs/${event.target.value}`)}
              className="block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm font-medium text-slate-800 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-500/20"
            >
              {session.organizations.map((o) => (
                <option key={o.id} value={o.id}>
                  {o.name}
                </option>
              ))}
            </select>
          </div>

          <nav aria-label="Main" className="flex gap-1 overflow-x-auto px-3 pb-3 md:flex-1 md:flex-col md:overflow-visible">
            {navItems.map((item) => (
              <NavLink
                key={item.label}
                to={`/orgs/${org.id}${item.to}`}
                end={item.end}
                className={({ isActive }) =>
                  `rounded-md px-3 py-2 text-sm font-medium whitespace-nowrap ${
                    isActive ? 'bg-indigo-50 text-indigo-700' : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900'
                  }`
                }
              >
                {item.label}
              </NavLink>
            ))}
          </nav>

          <div className="hidden border-t border-slate-200 p-4 md:block">
            <p className="truncate text-sm font-medium text-slate-800" title={session.user.email}>
              {session.user.email}
            </p>
            <div className="mt-2 flex items-center justify-between">
              <Badge tone={org.role === 'owner' ? 'indigo' : 'slate'}>{org.role}</Badge>
              <Button variant="ghost" size="sm" onClick={signOut} loading={loggingOut}>
                Sign out
              </Button>
            </div>
          </div>
        </aside>

        <div className="min-w-0 flex-1 md:pl-60">
          <div className="flex items-center justify-end border-b border-slate-200 bg-white px-4 py-2 md:hidden">
            <Button variant="ghost" size="sm" onClick={signOut} loading={loggingOut}>
              Sign out
            </Button>
          </div>
          <main className="mx-auto max-w-6xl px-4 py-8 sm:px-8">
            <Outlet />
          </main>
        </div>
      </div>
    </OrgContext>
  )
}
