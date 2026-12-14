import { Link, useNavigate } from 'react-router'
import { useOrgPath } from '../auth/OrgContext'
import { formatDuration } from '../lib/format'
import type { Execution } from '../lib/types'
import { StatusBadge } from './Badge'
import { IdText } from './IdText'
import { Table, type Column } from './Table'
import { RelativeTime } from './Time'

export function ExecutionTable({ executions, showEvent = true }: { executions: Execution[]; showEvent?: boolean }) {
  const orgPath = useOrgPath()
  const navigate = useNavigate()

  const columns: Column<Execution>[] = [
    {
      header: 'Execution',
      cell: (e) => (
        <Link to={orgPath(`/executions/${e.id}`)} className="hover:underline" onClick={(event) => event.stopPropagation()}>
          <IdText id={e.id} />
        </Link>
      ),
    },
    { header: 'Status', cell: (e) => <StatusBadge status={e.status} /> },
    {
      header: 'Workflow',
      cell: (e) => (
        <span className="font-medium text-slate-100">
          {e.workflow_name} <span className="font-normal text-slate-500">v{e.workflow_version}</span>
        </span>
      ),
    },
    ...(showEvent ? [{ header: 'Event', cell: (e: Execution) => <span className="font-mono text-xs">{e.event_name}</span> }] : []),
    { header: 'Duration', cell: (e) => <span className="tabular-nums">{formatDuration(e.created_at, e.finished_at)}</span> },
    { header: 'Started', cell: (e) => <RelativeTime iso={e.created_at} /> },
  ]

  return (
    <Table
      caption="Executions"
      columns={columns}
      rows={executions}
      rowKey={(e) => e.id}
      onRowClick={(e) => navigate(orgPath(`/executions/${e.id}`))}
    />
  )
}
