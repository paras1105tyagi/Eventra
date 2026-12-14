import { AlertTriangle, CheckCircle2, Radio, RotateCcw, Workflow, XCircle } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { useOrg, useOrgPath } from '../auth/OrgContext'
import { ErrorAlert } from '../components/Alert'
import { Badge } from '../components/Badge'
import { Card, KpiCard } from '../components/Card'
import { ExecutionsChart, Legend, LiveDot, OutcomeDonut, RangeTabs, StackedBars, SuccessRing } from '../components/charts'
import { EmptyState } from '../components/EmptyState'
import { ExecutionTable } from '../components/ExecutionTable'
import { PageHeader } from '../components/PageHeader'
import { LoadingBlock } from '../components/Spinner'
import { statusColors } from '../lib/chartColors'
import { apiKeysApi, executionsApi, statsApi, workflowsApi } from '../lib/endpoints'
import { percent } from '../lib/format'
import { useInterval, useQuery } from '../lib/hooks'
import type { StatsRange } from '../lib/types'

function SetupStep({ done, title, to, linkLabel }: { done: boolean; title: string; to: string; linkLabel: string }) {
  return (
    <li className="flex items-center justify-between gap-4 py-3">
      <span className="flex items-center gap-3 text-sm">
        {done ? (
          <CheckCircle2 className="size-5 text-emerald-400" aria-hidden="true" />
        ) : (
          <span className="size-5 rounded-full border border-slate-600" aria-hidden="true" />
        )}
        <span className={done ? 'text-slate-500 line-through' : 'text-slate-200'}>{title}</span>
        <span className="sr-only">{done ? '(done)' : '(to do)'}</span>
      </span>
      {!done && (
        <Link to={to} className="text-sm font-medium text-indigo-400 hover:text-indigo-300">
          {linkLabel} →
        </Link>
      )}
    </li>
  )
}

export function OverviewPage() {
  const org = useOrg()
  const orgPath = useOrgPath()
  const [range, setRange] = useState<StatsRange>('1h')
  const stats = useQuery(`stats|${org.id}|${range}`, (signal) => statsApi.org(org.id, range, signal))
  const executions = useQuery(`overview-executions|${org.id}`, (signal) => executionsApi.list(org.id, {}, signal))
  const workflows = useQuery(`workflows|${org.id}`, (signal) => workflowsApi.list(org.id, signal))
  const keys = useQuery(`api-keys|${org.id}`, (signal) => apiKeysApi.list(org.id, signal))

  useInterval(() => {
    stats.refresh()
    executions.refresh()
  }, 5000)

  const recent = executions.data?.items ?? []
  const hasKey = keys.data?.some((k) => !k.revoked_at) ?? false
  const hasWorkflow = (workflows.data?.length ?? 0) > 0
  const hasExecution = recent.length > 0
  const setupLoaded = keys.data !== undefined && workflows.data !== undefined && executions.data !== undefined
  const showSetup = setupLoaded && !(hasKey && hasWorkflow && hasExecution)

  const s = stats.data
  const t = s?.totals
  const activeWorkflows = workflows.data?.filter((w) => w.enabled).length

  return (
    <>
      <PageHeader
        title={org.name}
        description="Live view of your events, workflow runs and delivery health."
        actions={
          <>
            <LiveDot />
            <RangeTabs value={range} onChange={setRange} />
          </>
        }
      />
      <div className="space-y-6">
        <ErrorAlert error={stats.error ?? executions.error ?? workflows.error ?? keys.error} onRetry={() => [stats, executions, workflows, keys].forEach((q) => q.reload())} />

        {showSetup && (
          <Card title="Get started" description="Three steps to your first automated workflow.">
            <ol className="divide-y divide-white/[0.06]">
              <SetupStep done={hasKey} title="Create an API key" to={orgPath('/api-keys')} linkLabel="API keys" />
              <SetupStep done={hasWorkflow} title="Create a workflow" to={orgPath('/workflows/new')} linkLabel="New workflow" />
              <SetupStep done={hasExecution} title="Send an event that matches it" to={orgPath('/api-keys')} linkLabel="Example request" />
            </ol>
          </Card>
        )}

        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-5">
          <KpiCard label="Events received" value={t?.events ?? '—'} icon={Radio} tone="indigo" />
          <KpiCard label="Workflow runs" value={t?.executions ?? '—'} hint={t ? `${t.running} running now` : undefined} icon={Workflow} tone="sky" />
          <KpiCard label="Succeeded" value={t?.succeeded ?? '—'} hint={t ? `${percent(t.success_rate)} success rate` : undefined} icon={CheckCircle2} tone="emerald" />
          <KpiCard label="Failed" value={t?.failed ?? '—'} hint="after all retries" icon={XCircle} tone="rose" />
          <KpiCard label="Saved by retries" value={s?.actions.recovered ?? '—'} hint="failed first, then succeeded" icon={RotateCcw} tone="amber" />
        </div>

        <div className="grid gap-6 lg:grid-cols-3">
          <Card
            className="lg:col-span-2"
            title="Workflow runs over time"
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
          <Card title="Delivery health">
            <div className="flex flex-col items-center gap-5 py-2">
              <SuccessRing rate={t?.success_rate ?? null} />
              <dl className="grid w-full grid-cols-2 gap-3 text-center">
                <div className="rounded-lg bg-white/[0.03] px-3 py-2">
                  <dt className="text-xs text-slate-400">Active workflows</dt>
                  <dd className="text-lg font-semibold text-slate-100 tabular-nums">{activeWorkflows ?? '—'}</dd>
                </div>
                <div className="rounded-lg bg-white/[0.03] px-3 py-2">
                  <dt className="text-xs text-slate-400">Running now</dt>
                  <dd className="text-lg font-semibold text-slate-100 tabular-nums">{t?.running ?? '—'}</dd>
                </div>
              </dl>
            </div>
          </Card>
        </div>

        <div className="grid gap-6 lg:grid-cols-3">
          <Card className="lg:col-span-2" title="Runs by workflow" description="Succeeded and failed runs in this range.">
            {!s ? (
              <LoadingBlock />
            ) : s.workflows.length === 0 ? (
              <EmptyState title="No workflow runs in this range" />
            ) : (
              <StackedBars label="Runs by workflow" data={s.workflows.map((w) => ({ name: w.name, succeeded: w.succeeded, failed: w.failed }))} />
            )}
          </Card>
          <Card title="Action outcomes" description="How each webhook or email ended.">
            {s ? <OutcomeDonut actions={s.actions} /> : <LoadingBlock />}
          </Card>
        </div>

        {s && s.failing_actions.length > 0 && (
          <Card title="Top failing actions" description="Actions that failed after using every attempt." flush>
            <ul className="divide-y divide-white/[0.05]">
              {s.failing_actions.map((f) => (
                <li key={`${f.type}|${f.target}`} className="flex items-start gap-4 px-5 py-3">
                  <AlertTriangle className="mt-0.5 size-4 shrink-0 text-rose-400" aria-hidden="true" />
                  <div className="min-w-0 flex-1">
                    <p className="flex items-center gap-2 text-sm text-slate-200">
                      <Badge tone="slate">{f.type}</Badge>
                      <span className="truncate font-mono text-xs">{f.target}</span>
                    </p>
                    {f.last_error && <p className="mt-1 truncate text-xs text-slate-400">{f.last_error}</p>}
                  </div>
                  <span className="text-sm font-semibold text-rose-300 tabular-nums">{f.failures}×</span>
                </li>
              ))}
            </ul>
          </Card>
        )}

        <Card
          title="Recent runs"
          description="The 10 most recent workflow runs."
          actions={
            <Link to={orgPath('/executions')} className="text-sm font-medium text-indigo-400 hover:text-indigo-300">
              View all →
            </Link>
          }
          flush
        >
          {!executions.data && executions.loading ? (
            <LoadingBlock />
          ) : recent.length === 0 ? (
            <EmptyState title="No executions yet" description="They appear here as soon as an event matches one of your workflows." />
          ) : (
            <ExecutionTable executions={recent.slice(0, 10)} />
          )}
        </Card>
      </div>
    </>
  )
}
