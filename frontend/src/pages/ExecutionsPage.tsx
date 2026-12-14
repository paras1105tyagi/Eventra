import { useCallback } from 'react'
import { useSearchParams } from 'react-router'
import { useOrg } from '../auth/OrgContext'
import { ErrorAlert } from '../components/Alert'
import { Button } from '../components/Button'
import { Card } from '../components/Card'
import { EmptyState } from '../components/EmptyState'
import { ExecutionTable } from '../components/ExecutionTable'
import { LoadMore } from '../components/LoadMore'
import { PageHeader } from '../components/PageHeader'
import { LoadingBlock } from '../components/Spinner'
import { executionsApi } from '../lib/endpoints'
import { useCursorList, useInterval } from '../lib/hooks'
import type { ExecutionStatus } from '../lib/types'

const firstPageSize = 50

const filters: { value: ExecutionStatus | ''; label: string }[] = [
  { value: '', label: 'All' },
  { value: 'running', label: 'Running' },
  { value: 'succeeded', label: 'Succeeded' },
  { value: 'failed', label: 'Failed' },
]

function parseStatus(value: string | null): ExecutionStatus | '' {
  return value === 'running' || value === 'succeeded' || value === 'failed' ? value : ''
}

export function ExecutionsPage() {
  const org = useOrg()
  const [params, setParams] = useSearchParams()
  const status = parseStatus(params.get('status'))

  const fetchPage = useCallback(
    (cursor: string | null, signal: AbortSignal) => executionsApi.list(org.id, { status, cursor }, signal),
    [org.id, status],
  )
  const list = useCursorList(`${org.id}|${status}`, fetchPage)
  const running = list.items.some((e) => e.status === 'running')
  const onFirstPage = list.items.length <= firstPageSize
  useInterval(list.reload, onFirstPage ? (running ? 2000 : 5000) : null)

  return (
    <>
      <PageHeader
        title="Executions"
        description="Each execution is one workflow run for one event."
        actions={
          <Button variant="secondary" onClick={list.reload}>
            Refresh
          </Button>
        }
      />

      <div role="group" aria-label="Filter by status" className="mb-4 inline-flex rounded-md bg-slate-100 p-1">
        {filters.map((f) => (
          <button
            key={f.label}
            type="button"
            aria-pressed={status === f.value}
            onClick={() => setParams(f.value ? { status: f.value } : {})}
            className={`rounded px-3 py-1.5 text-sm font-medium ${
              status === f.value ? 'bg-white text-slate-900 shadow-sm' : 'text-slate-600 hover:text-slate-900'
            }`}
          >
            {f.label}
          </button>
        ))}
      </div>

      <div className="space-y-4">
        <ErrorAlert error={list.error} onRetry={list.reload} />
        <Card flush>
          {list.items.length === 0 && list.loading ? (
            <LoadingBlock />
          ) : list.items.length === 0 && !list.error ? (
            <EmptyState
              title={status ? `No ${status} executions` : 'No executions yet'}
              description="Executions appear when an event matches an enabled workflow and the worker picks it up."
            />
          ) : (
            <>
              <ExecutionTable executions={list.items} />
              <LoadMore hasMore={list.hasMore} loading={list.loading} onLoadMore={list.loadMore} />
            </>
          )}
        </Card>
      </div>
    </>
  )
}
