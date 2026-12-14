import { useCallback, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { useIsOwner, useOrg, useOrgPath } from '../auth/OrgContext'
import { ErrorAlert } from '../components/Alert'
import { Badge } from '../components/Badge'
import { Button } from '../components/Button'
import { buttonClass } from '../components/buttonStyles'
import { Card } from '../components/Card'
import { ConfirmDialog } from '../components/Dialog'
import { DetailList } from '../components/DetailList'
import { PageHeader } from '../components/PageHeader'
import { LoadingBlock } from '../components/Spinner'
import { Table, type Column } from '../components/Table'
import { RelativeTime } from '../components/Time'
import { ApiError } from '../lib/api'
import { workflowsApi } from '../lib/endpoints'
import { actionTarget, formatDateTime } from '../lib/format'
import { useAction, useQuery } from '../lib/hooks'
import type { WorkflowVersion } from '../lib/types'
import { NotFound } from './NotFound'
import { EnabledBadge } from './WorkflowsPage'

function ActionList({ version }: { version: WorkflowVersion }) {
  return (
    <ol className="space-y-2">
      {version.actions.map((action, i) => (
        <li key={i} className="flex items-center gap-3 text-sm">
          <span className="grid size-6 shrink-0 place-items-center rounded-full bg-slate-100 text-xs font-semibold text-slate-600">{i + 1}</span>
          <Badge tone="indigo">{action.type}</Badge>
          <span className="min-w-0 truncate font-mono text-xs text-slate-600">
            {actionTarget(action.type, action.config as unknown as Record<string, unknown>)}
          </span>
          {action.type === 'email' && <span className="truncate text-xs text-slate-500">“{action.config.subject}”</span>}
        </li>
      ))}
    </ol>
  )
}

export function WorkflowDetailPage() {
  const { workflowId = '' } = useParams()
  const org = useOrg()
  const orgPath = useOrgPath()
  const isOwner = useIsOwner()
  const navigate = useNavigate()
  const [confirmArchive, setConfirmArchive] = useState(false)
  const [rollbackTo, setRollbackTo] = useState<WorkflowVersion | null>(null)

  const workflow = useQuery(`workflow|${org.id}|${workflowId}`, (signal) => workflowsApi.get(org.id, workflowId, signal))
  const versions = useQuery(`workflow-versions|${org.id}|${workflowId}`, (signal) => workflowsApi.versions(org.id, workflowId, signal))

  const reloadAll = () => {
    workflow.reload()
    versions.reload()
  }

  const toggle = useAction(useCallback((enabled: boolean) => workflowsApi.setEnabled(org.id, workflowId, enabled), [org.id, workflowId]))
  const archive = useAction(useCallback(() => workflowsApi.archive(org.id, workflowId).then(() => true), [org.id, workflowId]))
  const activate = useAction(useCallback((version: number) => workflowsApi.activate(org.id, workflowId, version), [org.id, workflowId]))

  if (workflow.error instanceof ApiError && workflow.error.status === 404) {
    return <NotFound message="This workflow does not exist in this organization, or it was archived." />
  }

  const data = workflow.data
  const activeId = data?.active_version.id

  const onToggle = async () => {
    if (data && (await toggle.run(!data.enabled))) {
      workflow.reload()
    }
  }

  const onArchive = async () => {
    if (await archive.run()) {
      navigate(orgPath('/workflows'), { replace: true })
    }
  }

  const onRollback = async () => {
    if (rollbackTo && (await activate.run(rollbackTo.version))) {
      setRollbackTo(null)
      reloadAll()
    }
  }

  const versionColumns: Column<WorkflowVersion>[] = [
    {
      header: 'Version',
      cell: (v) => (
        <span className="flex items-center gap-2 font-medium text-slate-900">
          v{v.version} {v.id === activeId && <Badge tone="emerald">active</Badge>}
        </span>
      ),
    },
    { header: 'Trigger', cell: (v) => <span className="font-mono text-xs">{v.event_name}</span> },
    { header: 'Actions', cell: (v) => <span className="text-xs text-slate-600">{v.actions.map((a) => a.type).join(', ')}</span> },
    { header: 'Created', cell: (v) => <RelativeTime iso={v.created_at} /> },
    ...(isOwner
      ? [
          {
            header: '',
            className: 'text-right',
            cell: (v: WorkflowVersion) =>
              v.id !== activeId && (
                <Button
                  variant="secondary"
                  size="sm"
                  onClick={() => {
                    activate.reset()
                    setRollbackTo(v)
                  }}
                >
                  {v.version < (data?.active_version.version ?? 0) ? 'Roll back' : 'Activate'}
                </Button>
              ),
          },
        ]
      : []),
  ]

  return (
    <>
      <PageHeader
        title={data?.name ?? 'Workflow'}
        back={{ label: 'Workflows', to: orgPath('/workflows') }}
        description={data && <EnabledBadge enabled={data.enabled} />}
        actions={
          isOwner &&
          data && (
            <>
              <Button variant="secondary" onClick={onToggle} loading={toggle.pending}>
                {data.enabled ? 'Disable' : 'Enable'}
              </Button>
              <Link to={orgPath(`/workflows/${data.id}/edit`)} className={buttonClass('secondary')}>
                Edit
              </Link>
              <Button
                variant="danger"
                onClick={() => {
                  archive.reset()
                  setConfirmArchive(true)
                }}
              >
                Archive
              </Button>
            </>
          )
        }
      />

      <div className="space-y-6">
        <ErrorAlert error={workflow.error} onRetry={workflow.reload} />
        <ErrorAlert error={toggle.error} />
        {!data && workflow.loading ? (
          <LoadingBlock />
        ) : (
          data && (
            <Card title={`Active version · v${data.active_version.version}`}>
              <div className="space-y-5">
                <DetailList
                  items={[
                    { label: 'Trigger event', value: <span className="font-mono text-xs">{data.active_version.event_name}</span> },
                    { label: 'Status', value: data.enabled ? 'Runs on every matching event' : 'Paused: matching events are ignored' },
                    { label: 'Created', value: formatDateTime(data.created_at) },
                    { label: 'Last changed', value: formatDateTime(data.updated_at) },
                  ]}
                />
                <div>
                  <h3 className="text-xs font-medium tracking-wide text-slate-500 uppercase">Actions</h3>
                  <div className="mt-2">
                    <ActionList version={data.active_version} />
                  </div>
                </div>
              </div>
            </Card>
          )
        )}

        <Card title="Version history" description="Every change creates a new immutable version. Activate an older one to roll back." flush>
          <div className={versions.error ? 'p-4' : ''}>
            <ErrorAlert error={versions.error} onRetry={versions.reload} />
          </div>
          {!versions.data && versions.loading ? (
            <LoadingBlock />
          ) : (
            versions.data && <Table caption="Workflow versions" columns={versionColumns} rows={versions.data} rowKey={(v) => v.id} />
          )}
        </Card>
      </div>

      <ConfirmDialog
        open={confirmArchive}
        title="Archive workflow?"
        message={
          <>
            <strong className="font-medium text-slate-900">{data?.name}</strong> will stop running and disappear from the list. Past executions are kept.
          </>
        }
        confirmLabel="Archive"
        pending={archive.pending}
        error={archive.error}
        onConfirm={onArchive}
        onClose={() => setConfirmArchive(false)}
      />

      <ConfirmDialog
        open={rollbackTo !== null}
        title={`Activate version ${rollbackTo?.version ?? ''}?`}
        message="New events will use this version's trigger and actions. Executions already running are not affected."
        confirmLabel={`Activate v${rollbackTo?.version ?? ''}`}
        tone="primary"
        pending={activate.pending}
        error={activate.error}
        onConfirm={onRollback}
        onClose={() => setRollbackTo(null)}
      />
    </>
  )
}
