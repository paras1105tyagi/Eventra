import { Link } from 'react-router'
import { useOrg, useOrgPath } from '../auth/OrgContext'
import { ErrorAlert } from '../components/Alert'
import { Card, StatCard } from '../components/Card'
import { EmptyState } from '../components/EmptyState'
import { ExecutionTable } from '../components/ExecutionTable'
import { PageHeader } from '../components/PageHeader'
import { LoadingBlock } from '../components/Spinner'
import { apiKeysApi, executionsApi, workflowsApi } from '../lib/endpoints'
import { useInterval, useQuery } from '../lib/hooks'

function SetupStep({ done, title, to, linkLabel }: { done: boolean; title: string; to: string; linkLabel: string }) {
  return (
    <li className="flex items-center justify-between gap-4 py-3">
      <span className="flex items-center gap-3 text-sm">
        <span
          className={`grid size-5 place-items-center rounded-full text-xs ${done ? 'bg-emerald-500 text-white' : 'border border-slate-300 text-transparent'}`}
          aria-hidden="true"
        >
          ✓
        </span>
        <span className={done ? 'text-slate-500 line-through' : 'text-slate-800'}>{title}</span>
        <span className="sr-only">{done ? '(done)' : '(to do)'}</span>
      </span>
      {!done && (
        <Link to={to} className="text-sm font-medium text-indigo-600 hover:text-indigo-500">
          {linkLabel} →
        </Link>
      )}
    </li>
  )
}

export function OverviewPage() {
  const org = useOrg()
  const orgPath = useOrgPath()
  const executions = useQuery(`overview-executions|${org.id}`, (signal) => executionsApi.list(org.id, {}, signal))
  const workflows = useQuery(`workflows|${org.id}`, (signal) => workflowsApi.list(org.id, signal))
  const keys = useQuery(`api-keys|${org.id}`, (signal) => apiKeysApi.list(org.id, signal))

  const recent = executions.data?.items ?? []
  const running = recent.filter((e) => e.status === 'running').length
  const failed = recent.filter((e) => e.status === 'failed').length
  const finished = recent.length - running
  const rate = finished > 0 ? Math.round(((finished - failed) / finished) * 100) : null
  const rateTone = rate === null ? 'slate' : rate >= 90 ? 'emerald' : rate >= 50 ? 'amber' : 'rose'
  useInterval(executions.reload, running > 0 ? 2000 : 5000)

  const hasKey = keys.data?.some((k) => !k.revoked_at) ?? false
  const hasWorkflow = (workflows.data?.length ?? 0) > 0
  const hasExecution = recent.length > 0
  const setupLoaded = keys.data !== undefined && workflows.data !== undefined && executions.data !== undefined
  const showSetup = setupLoaded && !(hasKey && hasWorkflow && hasExecution)

  return (
    <>
      <PageHeader title={org.name} description="Overview of your organization's recent activity." />
      <div className="space-y-6">
        <ErrorAlert error={executions.error ?? workflows.error ?? keys.error} onRetry={() => [executions, workflows, keys].forEach((q) => q.reload())} />

        {showSetup && (
          <Card title="Get started" description="Three steps to your first automated workflow.">
            <ol className="divide-y divide-slate-100">
              <SetupStep done={hasKey} title="Create an API key" to={orgPath('/api-keys')} linkLabel="API keys" />
              <SetupStep done={hasWorkflow} title="Create a workflow" to={orgPath('/workflows/new')} linkLabel="New workflow" />
              <SetupStep done={hasExecution} title="Send an event that matches it" to={orgPath('/api-keys')} linkLabel="Example request" />
            </ol>
          </Card>
        )}

        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <StatCard label="Active workflows" value={workflows.data ? workflows.data.filter((w) => w.enabled).length : '—'} />
          <StatCard label="Success rate (last 50)" value={rate === null ? '—' : `${rate}%`} tone={rateTone} />
          <StatCard label="Failed (last 50)" value={executions.data ? failed : '—'} tone={failed > 0 ? 'rose' : 'slate'} />
          <StatCard label="Running" value={executions.data ? running : '—'} tone={running > 0 ? 'amber' : 'slate'} />
        </div>

        <Card
          title="Recent executions"
          description="The 10 most recent workflow runs."
          actions={
            <Link to={orgPath('/executions')} className="text-sm font-medium text-indigo-600 hover:text-indigo-500">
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
