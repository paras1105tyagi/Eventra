import { Link, useNavigate } from 'react-router'
import { useIsOwner, useOrg, useOrgPath } from '../auth/OrgContext'
import { ErrorAlert } from '../components/Alert'
import { Badge } from '../components/Badge'
import { buttonClass } from '../components/buttonStyles'
import { Card } from '../components/Card'
import { EmptyState } from '../components/EmptyState'
import { PageHeader } from '../components/PageHeader'
import { LoadingBlock } from '../components/Spinner'
import { Table, type Column } from '../components/Table'
import { RelativeTime } from '../components/Time'
import { workflowsApi } from '../lib/endpoints'
import { useQuery } from '../lib/hooks'
import type { Workflow } from '../lib/types'

export function EnabledBadge({ enabled }: { enabled: boolean }) {
  return <Badge tone={enabled ? 'emerald' : 'slate'}>{enabled ? 'enabled' : 'disabled'}</Badge>
}

export function WorkflowsPage() {
  const org = useOrg()
  const orgPath = useOrgPath()
  const isOwner = useIsOwner()
  const navigate = useNavigate()
  const query = useQuery(`workflows|${org.id}`, (signal) => workflowsApi.list(org.id, signal))

  const columns: Column<Workflow>[] = [
    {
      header: 'Name',
      cell: (w) => (
        <Link to={orgPath(`/workflows/${w.id}`)} className="font-medium text-slate-900 hover:underline" onClick={(e) => e.stopPropagation()}>
          {w.name}
        </Link>
      ),
    },
    { header: 'Trigger', cell: (w) => <span className="font-mono text-xs">{w.active_version.event_name}</span> },
    {
      header: 'Actions',
      cell: (w) => (
        <div className="flex gap-1">
          {w.active_version.actions.map((a, i) => (
            <Badge key={i} tone="indigo">
              {a.type}
            </Badge>
          ))}
        </div>
      ),
    },
    { header: 'Version', cell: (w) => <span className="tabular-nums">v{w.active_version.version}</span> },
    { header: 'Status', cell: (w) => <EnabledBadge enabled={w.enabled} /> },
    { header: 'Updated', cell: (w) => <RelativeTime iso={w.updated_at} /> },
  ]

  const createLink = isOwner && (
    <Link to={orgPath('/workflows/new')} className={buttonClass('primary')}>
      New workflow
    </Link>
  )

  return (
    <>
      <PageHeader title="Workflows" description="Workflows run actions when a matching event arrives." actions={createLink} />
      <div className="space-y-4">
        <ErrorAlert error={query.error} onRetry={query.reload} />
        <Card flush>
          {!query.data && query.loading ? (
            <LoadingBlock />
          ) : query.data && query.data.length === 0 ? (
            <EmptyState
              title="No workflows yet"
              description={isOwner ? 'Create a workflow to send a webhook or an email when an event arrives.' : 'Ask an owner of this organization to create one.'}
              action={createLink}
            />
          ) : (
            query.data && (
              <Table caption="Workflows" columns={columns} rows={query.data} rowKey={(w) => w.id} onRowClick={(w) => navigate(orgPath(`/workflows/${w.id}`))} />
            )
          )}
        </Card>
      </div>
    </>
  )
}
