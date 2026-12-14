import { useCallback } from 'react'
import { Link, useParams } from 'react-router'
import { useIsOwner, useOrg, useOrgPath } from '../auth/OrgContext'
import { ErrorAlert } from '../components/Alert'
import { Button } from '../components/Button'
import { Badge, StatusBadge } from '../components/Badge'
import { Card } from '../components/Card'
import { CodeBlock } from '../components/CodeBlock'
import { DetailList } from '../components/DetailList'
import { PageHeader } from '../components/PageHeader'
import { LoadingBlock } from '../components/Spinner'
import { RelativeTime } from '../components/Time'
import { ApiError } from '../lib/api'
import { executionsApi } from '../lib/endpoints'
import { actionTarget, formatDateTime, formatDuration } from '../lib/format'
import { useAction, useInterval, useQuery } from '../lib/hooks'
import type { ActionAttempt, ActionRun } from '../lib/types'
import { NotFound } from './NotFound'

function AttemptHistory({ attempts }: { attempts: ActionAttempt[] }) {
  if (attempts.length === 0) {
    return null
  }
  return (
    <ol className="mt-2 ml-9 space-y-1 border-l border-slate-800 pl-4">
      {attempts.map((a) => (
        <li key={a.attempt} className="flex flex-wrap items-baseline gap-x-3 gap-y-1 text-xs">
          <span className="font-medium text-slate-300">Attempt {a.attempt}</span>
          <span className={a.status === 'succeeded' ? 'text-emerald-300' : 'text-rose-300'}>{a.status}</span>
          <span className="text-slate-400">
            <RelativeTime iso={a.finished_at} /> · {formatDuration(a.started_at, a.finished_at)}
          </span>
          {a.error && <span className="w-full font-mono break-words text-rose-300">{a.error}</span>}
        </li>
      ))}
    </ol>
  )
}

function ActionRunItem({ run }: { run: ActionRun }) {
  return (
    <li className="px-5 py-4">
      <div className="flex flex-wrap items-center gap-3">
        <span className="grid size-6 place-items-center rounded-full bg-slate-800 text-xs font-semibold text-slate-400">{run.position + 1}</span>
        <Badge tone="indigo">{run.type}</Badge>
        <span className="min-w-0 flex-1 truncate font-mono text-xs text-slate-400" title={actionTarget(run.type, run.config)}>
          {actionTarget(run.type, run.config)}
        </span>
        <StatusBadge status={run.status} />
      </div>
      <div className="mt-2 flex flex-wrap gap-x-6 gap-y-1 pl-9 text-xs text-slate-400">
        <span>
          Attempts:{' '}
          <span className="tabular-nums text-slate-300">
            {run.attempts} of {run.max_attempts}
          </span>
        </span>
        {run.status === 'pending' && run.next_attempt_at && run.attempts > 0 && (
          <span className="text-amber-300">
            Next attempt <RelativeTime iso={run.next_attempt_at} />
          </span>
        )}
        {run.finished_at && <span>Finished {formatDateTime(run.finished_at)}</span>}
      </div>
      {run.status === 'failed' && run.last_error && (
        <p className="mt-2 ml-9 rounded-md bg-rose-500/10 px-3 py-2 font-mono text-xs break-words text-rose-300">{run.last_error}</p>
      )}
      <AttemptHistory attempts={run.history} />
      <details className="mt-2 ml-9">
        <summary className="cursor-pointer text-xs text-slate-400 hover:text-slate-300">Configuration</summary>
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
  const isOwner = useIsOwner()
  const execution = query.data
  useInterval(query.refresh, execution?.status === 'running' ? 2000 : null)
  const retry = useAction(useCallback(() => executionsApi.retry(org.id, executionId), [org.id, executionId]))

  const onRetry = async () => {
    if (await retry.run()) {
      query.reload()
    }
  }

  if (query.error instanceof ApiError && query.error.status === 404) {
    return <NotFound message="This execution does not exist in this organization." />
  }

  return (
    <>
      <PageHeader
        title={execution ? `${execution.workflow_name} · ${execution.event_name}` : 'Execution'}
        back={{ label: 'Executions', to: orgPath('/executions') }}
        actions={
          execution && (
            <>
              <StatusBadge status={execution.status} />
              {isOwner && execution.status === 'failed' && (
                <Button variant="secondary" onClick={onRetry} loading={retry.pending}>
                  Retry failed actions
                </Button>
              )}
            </>
          )
        }
      />
      <div className="space-y-6">
        <ErrorAlert error={query.error} onRetry={query.reload} />
        <ErrorAlert error={retry.error} />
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
                        <Link to={orgPath(`/workflows/${execution.workflow_id}`)} className="font-medium text-indigo-400 hover:text-indigo-300">
                          {execution.workflow_name} (version {execution.workflow_version})
                        </Link>
                      ),
                    },
                    {
                      label: 'Event',
                      value: (
                        <Link to={orgPath(`/events/${execution.event_id}`)} className="font-mono text-xs text-indigo-400 hover:text-indigo-300">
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
              <Card title="Actions" description="Actions run in parallel. Temporary failures are retried with backoff; every attempt is listed." flush>
                <ol className="divide-y divide-slate-800/70">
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
