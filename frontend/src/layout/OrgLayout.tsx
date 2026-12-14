import { Activity, Building2, KeyRound, LayoutDashboard, Radio, Settings, Workflow } from 'lucide-react'
import { useNavigate, useParams } from 'react-router'
import { OrgContext } from '../auth/OrgContext'
import { useSession } from '../auth/useAuth'
import { Badge } from '../components/Badge'
import { NotFound } from '../pages/NotFound'
import { AppShell } from './AppShell'

export function OrgLayout() {
  const { orgId } = useParams()
  const session = useSession()
  const navigate = useNavigate()
  const org = session.organizations.find((o) => o.id === orgId)

  if (!org) {
    return <NotFound />
  }

  const base = `/orgs/${org.id}`
  const nav = [
    { to: base, label: 'Overview', icon: LayoutDashboard, end: true },
    { to: `${base}/events`, label: 'Events', icon: Radio },
    { to: `${base}/workflows`, label: 'Workflows', icon: Workflow },
    { to: `${base}/executions`, label: 'Executions', icon: Activity },
    { to: `${base}/api-keys`, label: 'API keys', icon: KeyRound },
    { to: `${base}/settings`, label: 'Settings', icon: Settings },
  ]

  const context =
    session.organizations.length > 1 ? (
      <>
        <label htmlFor="org-switcher" className="sr-only">
          Organization
        </label>
        <select
          id="org-switcher"
          value={org.id}
          onChange={(event) => navigate(`/orgs/${event.target.value}`)}
          className="block w-full rounded-lg border border-white/10 bg-white/5 px-2.5 py-2 text-sm font-medium text-slate-100 focus:border-indigo-400 focus:outline-none focus:ring-2 focus:ring-indigo-500/30"
        >
          {session.organizations.map((o) => (
            <option key={o.id} value={o.id}>
              {o.name}
            </option>
          ))}
        </select>
      </>
    ) : (
      <div className="flex items-center gap-2.5 rounded-lg border border-white/10 bg-white/5 px-3 py-2">
        <Building2 className="size-4 shrink-0 text-indigo-300" aria-hidden="true" />
        <span className="truncate text-sm font-medium text-slate-100">{org.name}</span>
      </div>
    )

  return (
    <OrgContext value={org}>
      <AppShell nav={nav} context={context} badge={<Badge tone={org.role === 'owner' ? 'indigo' : 'slate'}>{org.role}</Badge>} />
    </OrgContext>
  )
}
