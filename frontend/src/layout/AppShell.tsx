import type { LucideIcon } from 'lucide-react'
import { LogOut } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { NavLink, Outlet, useNavigate } from 'react-router'
import { useAuth, useSession } from '../auth/useAuth'
import { Logo } from '../components/Logo'

export interface NavItem {
  to: string
  label: string
  icon: LucideIcon
  end?: boolean
}

interface AppShellProps {
  nav: NavItem[]
  context: ReactNode
  badge: ReactNode
}

export function AppShell({ nav, context, badge }: AppShellProps) {
  const session = useSession()
  const { logout } = useAuth()
  const navigate = useNavigate()
  const [loggingOut, setLoggingOut] = useState(false)

  const signOut = () => {
    setLoggingOut(true)
    logout().finally(() => navigate('/login', { replace: true }))
  }

  return (
    <div className="min-h-screen md:flex">
      <aside className="border-b border-white/[0.06] bg-slate-950/80 backdrop-blur md:fixed md:inset-y-0 md:flex md:w-64 md:flex-col md:border-r md:border-b-0">
        <div className="flex h-16 items-center px-5">
          <Logo className="text-slate-50" />
        </div>

        <div className="px-3 pb-4">{context}</div>

        <nav aria-label="Main" className="flex gap-1 overflow-x-auto px-3 pb-3 md:flex-1 md:flex-col md:overflow-visible">
          {nav.map((item) => (
            <NavLink
              key={item.label}
              to={item.to}
              end={item.end}
              className={({ isActive }) =>
                `group flex items-center gap-3 rounded-lg px-3 py-2 text-sm font-medium whitespace-nowrap transition-colors ${
                  isActive
                    ? 'bg-gradient-to-r from-indigo-500/20 to-violet-500/5 text-white ring-1 ring-indigo-400/20 ring-inset'
                    : 'text-slate-400 hover:bg-white/5 hover:text-slate-100'
                }`
              }
            >
              <item.icon className="size-4 shrink-0" aria-hidden="true" />
              {item.label}
            </NavLink>
          ))}
        </nav>

        <div className="hidden border-t border-white/[0.06] p-4 md:block">
          <div className="flex items-center gap-3">
            <span className="grid size-9 shrink-0 place-items-center rounded-full bg-gradient-to-br from-slate-700 to-slate-800 text-sm font-semibold text-slate-200 uppercase ring-1 ring-white/10" aria-hidden="true">
              {session.user.email.charAt(0)}
            </span>
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-medium text-slate-200" title={session.user.email}>
                {session.user.email}
              </p>
              <div className="mt-0.5">{badge}</div>
            </div>
            <button
              type="button"
              onClick={signOut}
              disabled={loggingOut}
              title="Sign out"
              className="rounded-lg p-2 text-slate-400 hover:bg-white/5 hover:text-slate-100 disabled:opacity-50"
            >
              <LogOut className="size-4" aria-hidden="true" />
              <span className="sr-only">Sign out</span>
            </button>
          </div>
        </div>
      </aside>

      <div className="min-w-0 flex-1 md:pl-64">
        <div className="flex items-center justify-end border-b border-white/[0.06] px-4 py-2 md:hidden">
          <button type="button" onClick={signOut} disabled={loggingOut} className="flex items-center gap-2 rounded-lg px-2 py-1 text-sm text-slate-300 hover:bg-white/5">
            <LogOut className="size-4" aria-hidden="true" />
            Sign out
          </button>
        </div>
        <main className="mx-auto max-w-7xl px-4 py-8 sm:px-8">
          <Outlet />
        </main>
      </div>
    </div>
  )
}
