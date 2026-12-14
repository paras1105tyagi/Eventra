import { useParams } from 'react-router'
import { useOrg, useOrgPath } from '../auth/OrgContext'
import { ErrorAlert } from '../components/Alert'
import { Card } from '../components/Card'
import { CodeBlock } from '../components/CodeBlock'
import { CopyButton } from '../components/CopyButton'
import { DetailList } from '../components/DetailList'
import { EmptyState } from '../components/EmptyState'
import { ExecutionTable } from '../components/ExecutionTable'
import { PageHeader } from '../components/PageHeader'
import { LoadingBlock } from '../components/Spinner'
import { ApiError } from '../lib/api'
import { eventsApi, executionsApi } from '../lib/endpoints'
import { formatDateTime } from '../lib/format'
import { useInterval, useQuery } from '../lib/hooks'
import { NotFound } from './NotFound'

export function EventDetailPage() {
  const { eventId = '' } = useParams()
  const org = useOrg()
  const orgPath = useOrgPath()
  const event = useQuery(`event|${org.id}|${eventId}`, (signal) => eventsApi.get(org.id, eventId, signal))
  const executions = useQuery(`event-executions|${org.id}|${eventId}`, (signal) =>
    executionsApi.list(org.id, { eventId }, signal),
  )
  const running = executions.data?.items.some((e) => e.status === 'running') ?? false
  const waiting = executions.data?.items.length === 0
  useInterval(executions.refresh, running ? 2000 : waiting ? 5000 : null)

  if (event.error instanceof ApiError && event.error.status === 404) {
    return <NotFound message="This event does not exist in this organization." />
  }

  return (
    <>
      <PageHeader title={event.data?.event_name ?? 'Event'} back={{ label: 'Events', to: orgPath('/events') }} />
      <div className="space-y-6">
        <ErrorAlert error={event.error} onRetry={event.reload} />
        {!event.data && event.loading ? (
          <LoadingBlock />
        ) : (
          event.data && (
            <>
              <Card title="Details">
                <DetailList
                  items={[
                    { label: 'Event ID', value: <span className="font-mono text-xs">{event.data.id}</span> },
                    { label: 'Event name', value: <span className="font-mono text-xs">{event.data.event_name}</span> },
                    {
                      label: 'Idempotency key',
                      value: event.data.idempotency_key ? <span className="font-mono text-xs">{event.data.idempotency_key}</span> : '—',
                    },
                    { label: 'Received', value: formatDateTime(event.data.received_at) },
                  ]}
                />
              </Card>
              <Card title="Payload" actions={<CopyButton value={JSON.stringify(event.data.payload, null, 2)} />}>
                <CodeBlock value={event.data.payload} className="max-h-96" />
              </Card>
            </>
          )
        )}

        <Card title="Executions" description="One execution per workflow that matched this event." flush>
          <div className={executions.error ? 'p-4' : ''}>
            <ErrorAlert error={executions.error} onRetry={executions.reload} />
          </div>
          {!executions.data && executions.loading ? (
            <LoadingBlock />
          ) : executions.data && executions.data.items.length === 0 ? (
            <EmptyState
              title="No executions"
              description="No enabled workflow listened for this event when it arrived, or the worker has not processed it yet."
            />
          ) : (
            executions.data && <ExecutionTable executions={executions.data.items} showEvent={false} />
          )}
        </Card>
      </div>
    </>
  )
}
