import { LayoutDashboard, ShieldCheck } from 'lucide-react'
import { Badge } from '../components/Badge'
import { AppShell } from './AppShell'

const nav = [{ to: '/admin', label: 'Platform overview', icon: LayoutDashboard, end: true }]

export function AdminLayout() {
  const context = (
    <div className="flex items-center gap-2.5 rounded-lg border border-violet-400/20 bg-violet-500/10 px-3 py-2">
      <ShieldCheck className="size-4 shrink-0 text-violet-300" aria-hidden="true" />
      <span className="text-sm font-medium text-violet-100">Platform admin</span>
    </div>
  )
  return <AppShell nav={nav} context={context} badge={<Badge tone="indigo">read-only</Badge>} />
}
