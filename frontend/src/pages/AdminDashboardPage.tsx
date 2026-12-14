import { Building2, CheckCircle2, Radio, Workflow, XCircle } from 'lucide-react'
import { useState } from 'react'
import { ErrorAlert } from '../components/Alert'
import { Card, KpiCard } from '../components/Card'
import { ExecutionsChart, Legend, LiveDot, OutcomeDonut, RangeTabs, StackedBars, SuccessRing } from '../components/charts'
import { EmptyState } from '../components/EmptyState'
import { PageHeader } from '../components/PageHeader'
import { LoadingBlock } from '../components/Spinner'
import { Table, type Column } from '../components/Table'
import { RelativeTime } from '../components/Time'
import { statusColors } from '../lib/chartColors'
import { statsApi } from '../lib/endpoints'
import { percent } from '../lib/format'
import { useInterval, useQuery } from '../lib/hooks'
import type { PlatformOrganization, StatsRange } from '../lib/types'

function RateBar({ rate }: { rate: number | null }) {
  if (rate === null) {
    return <span className="text-slate-500">—</span>
  }
  const value = Math.round(rate * 100)
  const color = value >= 90 ? statusColors.succeeded : value >= 60 ? statusColors.running : statusColors.failed
  return (
    <div className="flex items-center gap-2">
      <div className="h-1.5 w-24 overflow-hidden rounded-full bg-slate-800" aria-hidden="true">
        <div className="h-full rounded-full" style={{ width: `${value}%`, backgroundColor: color }} />
      </div>
      <span className="w-10 text-right font-medium text-slate-200 tabular-nums">{value}%</span>
    </div>
  )
}

const columns: Column<PlatformOrganization>[] = [
  {
    header: 'Company',
    cell: (o) => (
      <span className="flex items-center gap-2.5">
        <span className="grid size-7 place-items-center rounded-md bg-indigo-500/15 text-xs font-semibold text-indigo-200 ring-1 ring-indigo-400/20 ring-inset" aria-hidden="true">
          {o.name.charAt(0)}
        </span>
        <span className="font-medium text-slate-100">{o.name}</span>
      </span>
    ),
  },
  { header: 'Members', cell: (o) => o.members, className: 'text-right tabular-nums' },
  { header: 'Events', cell: (o) => o.events, className: 'text-right tabular-nums' },
  { header: 'Runs', cell: (o) => o.executions, className: 'text-right tabular-nums' },
  { header: 'Failed', cell: (o) => <span className={o.failed > 0 ? 'text-rose-300' : ''}>{o.failed}</span>, className: 'text-right tabular-nums' },
  { header: 'Success rate', cell: (o) => <RateBar rate={o.success_rate} /> },
  { header: 'Last event', cell: (o) => (o.last_event_at ? <RelativeTime iso={o.last_event_at} /> : <span className="text-slate-500">never</span>) },
]

export function AdminDashboardPage() {
  const [range, setRange] = useState<StatsRange>('1h')
  const stats = useQuery(`platform-stats|${range}`, (signal) => statsApi.platform(range, signal))
  useInterval(stats.refresh, 5000)

  const s = stats.data
  const t = s?.totals
  const orgs = s?.organizations ?? []
  const active = orgs.filter((o) => o.executions > 0)

  return (
    <>
      <PageHeader
        title="Platform overview"
        description="Every company on Eventra. Read-only: admins can see health, not change tenant data."
        actions={
          <>
            <LiveDot />
            <RangeTabs value={range} onChange={setRange} />
          </>
        }
      />
      <div className="space-y-6">
        <ErrorAlert error={stats.error} onRetry={stats.reload} />

        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-5">
          <KpiCard label="Companies" value={s ? orgs.length : '—'} hint={s ? `${active.length} active in range` : undefined} icon={Building2} tone="indigo" />
          <KpiCard label="Events received" value={t?.events ?? '—'} icon={Radio} tone="sky" />
          <KpiCard label="Workflow runs" value={t?.executions ?? '—'} hint={t ? `${t.running} running now` : undefined} icon={Workflow} tone="amber" />
          <KpiCard label="Succeeded" value={t?.succeeded ?? '—'} hint={t ? `${percent(t.success_rate)} success rate` : undefined} icon={CheckCircle2} tone="emerald" />
          <KpiCard label="Failed" value={t?.failed ?? '—'} hint="after all retries" icon={XCircle} tone="rose" />
        </div>

        <div className="grid gap-6 lg:grid-cols-3">
          <Card
            className="lg:col-span-2"
            title="Runs across all companies"
            actions={
              <Legend
                items={[
                  { label: 'Succeeded', color: statusColors.succeeded },
                  { label: 'Failed', color: statusColors.failed },
                  { label: 'Running', color: statusColors.running },
                ]}
              />
            }
          >
            {s ? <ExecutionsChart series={s.series} stepSeconds={s.step_seconds} /> : <LoadingBlock />}
          </Card>
          <Card title="Platform health">
            <div className="grid place-items-center py-2">
              <SuccessRing rate={t?.success_rate ?? null} label="platform success" />
            </div>
            {s && <div className="mt-4"><OutcomeDonut actions={s.actions} /></div>}
          </Card>
        </div>

        <Card
          title="Runs by company"
          description="Who is sending traffic, and whose deliveries are failing."
          actions={
            <Legend
              items={[
                { label: 'Succeeded', color: statusColors.succeeded },
                { label: 'Failed', color: statusColors.failed },
              ]}
            />
          }
        >
          {!s ? (
            <LoadingBlock />
          ) : active.length === 0 ? (
            <EmptyState title="No runs in this range" />
          ) : (
            <StackedBars label="Runs by company" data={active.map((o) => ({ name: o.name, succeeded: o.succeeded, failed: o.failed }))} />
          )}
        </Card>

        <Card title="Companies" description={`${orgs.length} organizations on the platform.`} flush>
          {!s ? <LoadingBlock /> : orgs.length === 0 ? <EmptyState title="No companies yet" /> : <Table caption="Companies" columns={columns} rows={orgs} rowKey={(o) => o.id} />}
        </Card>
      </div>
    </>
  )
}
