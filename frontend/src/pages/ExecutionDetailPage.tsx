import { Link, useParams } from 'react-router'
import { useOrg, useOrgPath } from '../auth/OrgContext'
import { ErrorAlert } from '../components/Alert'
import { Badge, StatusBadge } from '../components/Badge'
import { Card } from '../components/Card'
import { CodeBlock } from '../components/CodeBlock'
import { DetailList } from '../components/DetailList'
import { PageHeader } from '../components/PageHeader'
import { LoadingBlock } from '../components/Spinner'
import { ApiError } from '../lib/api'
import { executionsApi } from '../lib/endpoints'
import { actionTarget, formatDateTime, formatDuration } from '../lib/format'
import { useInterval, useQuery } from '../lib/hooks'
import type { ActionRun } from '../lib/types'
import { NotFound } from './NotFound'

function ActionRunItem({ run }: { run: ActionRun }) {
  return (
    <li className="px-5 py-4">
      <div className="flex flex-wrap items-center gap-3">
        <span className="grid size-6 place-items-center rounded-full bg-slate-100 text-xs font-semibold text-slate-600">{run.position + 1}</span>
        <Badge tone="indigo">{run.type}</Badge>
        <span className="min-w-0 flex-1 truncate font-mono text-xs text-slate-600" title={actionTarget(run.type, run.config)}>
          {actionTarget(run.type, run.config)}
        </span>
        <StatusBadge status={run.status} />
      </div>
      <div className="mt-2 flex flex-wrap gap-x-6 gap-y-1 pl-9 text-xs text-slate-500">
        <span>
          Attempts: <span className="tabular-nums text-slate-700">{run.attempts}</span>
        </span>
        <span>
          Duration: <span className="tabular-nums text-slate-700">{formatDuration(run.created_at, run.finished_at)}</span>
        </span>
        {run.finished_at && <span>Finished {formatDateTime(run.finished_at)}</span>}
      </div>
      {run.last_error && (
        <p className="mt-2 ml-9 rounded-md bg-rose-50 px-3 py-2 font-mono text-xs break-words text-rose-700">{run.last_error}</p>
      )}
      <details className="mt-2 ml-9">
        <summary className="cursor-pointer text-xs text-slate-500 hover:text-slate-700">Configuration</summary>
        <CodeBlock value={run.config} className="mt-2" />
      </details>
    </li>
  )
}

export function ExecutionDetailPage() {
  const { executionId = '' } = useParams()
  const org = useOrg()
  const orgPath = useOrgPath()
  const query = useQuery(`execution|${org.id}|${executionId}`, (signal) => executionsApi.get(org.id, executionId, signal))
  const execution = query.data
  useInterval(query.reload, execution?.status === 'running' ? 2000 : null)

  if (query.error instanceof ApiError && query.error.status === 404) {
    return <NotFound message="This execution does not exist in this organization." />
  }

  return (
    <>
      <PageHeader
        title={execution ? `${execution.workflow_name} · ${execution.event_name}` : 'Execution'}
        back={{ label: 'Executions', to: orgPath('/executions') }}
        actions={execution && <StatusBadge status={execution.status} />}
      />
      <div className="space-y-6">
        <ErrorAlert error={query.error} onRetry={query.reload} />
        {!execution && query.loading ? (
          <LoadingBlock />
        ) : (
          execution && (
            <>
              <Card title="Details">
                <DetailList
                  items={[
                    { label: 'Execution ID', value: <span className="font-mono text-xs">{execution.id}</span> },
                    {
                      label: 'Workflow',
                      value: (
                        <Link to={orgPath(`/workflows/${execution.workflow_id}`)} className="font-medium text-indigo-600 hover:text-indigo-500">
                          {execution.workflow_name} (version {execution.workflow_version})
                        </Link>
                      ),
                    },
                    {
                      label: 'Event',
                      value: (
                        <Link to={orgPath(`/events/${execution.event_id}`)} className="font-mono text-xs text-indigo-600 hover:text-indigo-500">
                          {execution.event_name}
                        </Link>
                      ),
                    },
                    { label: 'Duration', value: formatDuration(execution.created_at, execution.finished_at) },
                    { label: 'Started', value: formatDateTime(execution.created_at) },
                    { label: 'Finished', value: execution.finished_at ? formatDateTime(execution.finished_at) : '—' },
                  ]}
                />
              </Card>
              <Card title="Actions" description="Actions run in parallel. Each one is recorded separately." flush>
                <ol className="divide-y divide-slate-100">
                  {(execution.action_runs ?? []).map((run) => (
                    <ActionRunItem key={run.id} run={run} />
                  ))}
                </ol>
              </Card>
            </>
          )
        )}
      </div>
    </>
  )
}
