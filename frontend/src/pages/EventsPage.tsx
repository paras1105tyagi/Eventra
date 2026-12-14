import { useCallback, useState, type FormEvent } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { useOrg, useOrgPath } from '../auth/OrgContext'
import { ErrorAlert } from '../components/Alert'
import { Button } from '../components/Button'
import { Card } from '../components/Card'
import { EmptyState } from '../components/EmptyState'
import { IdText } from '../components/IdText'
import { LoadMore } from '../components/LoadMore'
import { PageHeader } from '../components/PageHeader'
import { LoadingBlock } from '../components/Spinner'
import { Table, type Column } from '../components/Table'
import { RelativeTime } from '../components/Time'
import { eventsApi } from '../lib/endpoints'
import { useCursorList } from '../lib/hooks'
import type { EventSummary } from '../lib/types'

export function EventsPage() {
  const org = useOrg()
  const orgPath = useOrgPath()
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const eventName = params.get('event_name') ?? ''
  const [draft, setDraft] = useState(eventName)
  const [draftFor, setDraftFor] = useState(eventName)
  if (draftFor !== eventName) {
    setDraftFor(eventName)
    setDraft(eventName)
  }

  const fetchPage = useCallback(
    (cursor: string | null, signal: AbortSignal) => eventsApi.list(org.id, { eventName, cursor }, signal),
    [org.id, eventName],
  )
  const list = useCursorList(`${org.id}|${eventName}`, fetchPage)

  const applyFilter = (event: FormEvent) => {
    event.preventDefault()
    const next = draft.trim()
    setParams(next ? { event_name: next } : {})
  }

  const columns: Column<EventSummary>[] = [
    {
      header: 'Event',
      cell: (e) => (
        <Link to={orgPath(`/events/${e.id}`)} className="font-mono text-xs font-medium text-slate-100 hover:underline" onClick={(ev) => ev.stopPropagation()}>
          {e.event_name}
        </Link>
      ),
    },
    { header: 'ID', cell: (e) => <IdText id={e.id} /> },
    {
      header: 'Idempotency key',
      cell: (e) => (e.idempotency_key ? <span className="font-mono text-xs">{e.idempotency_key}</span> : <span className="text-slate-500">—</span>),
      className: 'max-w-xs truncate',
    },
    { header: 'Received', cell: (e) => <RelativeTime iso={e.received_at} /> },
  ]

  return (
    <>
      <PageHeader
        title="Events"
        description="Everything your applications sent to Eventra, newest first."
        actions={
          <Button variant="secondary" onClick={list.reload}>
            Refresh
          </Button>
        }
      />

      <form onSubmit={applyFilter} className="mb-4 flex flex-wrap items-end gap-2" role="search">
        <div className="w-full max-w-xs">
          <label htmlFor="event-filter" className="sr-only">
            Filter by event name
          </label>
          <input
            id="event-filter"
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            placeholder="Filter by exact event name, e.g. order.created"
            className="block w-full rounded-md border border-slate-700 bg-slate-900 px-3 py-2 text-sm shadow-sm placeholder:text-slate-500 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-500/20"
          />
        </div>
        <Button type="submit" variant="secondary">
          Apply
        </Button>
        {eventName && (
          <Button
            variant="ghost"
            onClick={() => {
              setDraft('')
              setParams({})
            }}
          >
            Clear
          </Button>
        )}
      </form>

      <div className="space-y-4">
        <ErrorAlert error={list.error} onRetry={list.reload} />
        <Card flush>
          {list.items.length === 0 && list.loading ? (
            <LoadingBlock />
          ) : list.items.length === 0 && !list.error ? (
            <EmptyState
              title={eventName ? `No "${eventName}" events` : 'No events yet'}
              description={
                eventName ? (
                  'Try a different event name.'
                ) : (
                  <>
                    Send your first event with an API key. See{' '}
                    <Link to={orgPath('/api-keys')} className="font-medium text-indigo-400 hover:text-indigo-300">
                      API keys
                    </Link>{' '}
                    for an example request.
                  </>
                )
              }
            />
          ) : (
            <>
              <Table caption="Events" columns={columns} rows={list.items} rowKey={(e) => e.id} onRowClick={(e) => navigate(orgPath(`/events/${e.id}`))} />
              <LoadMore hasMore={list.hasMore} loading={list.loading} onLoadMore={list.loadMore} />
            </>
          )}
        </Card>
      </div>
    </>
  )
}
