import { useCallback, useState, type FormEvent } from 'react'
import { useIsOwner, useOrg } from '../auth/OrgContext'
import { Alert, ErrorAlert } from '../components/Alert'
import { Badge } from '../components/Badge'
import { Button } from '../components/Button'
import { Card } from '../components/Card'
import { CodeBlock } from '../components/CodeBlock'
import { CopyButton } from '../components/CopyButton'
import { ConfirmDialog, Dialog } from '../components/Dialog'
import { EmptyState } from '../components/EmptyState'
import { TextField } from '../components/Field'
import { PageHeader } from '../components/PageHeader'
import { LoadingBlock } from '../components/Spinner'
import { Table, type Column } from '../components/Table'
import { RelativeTime } from '../components/Time'
import { apiKeysApi } from '../lib/endpoints'
import { useAction, useQuery } from '../lib/hooks'
import type { ApiKey, CreatedApiKey } from '../lib/types'
import { limits } from '../lib/validation'

function exampleRequest(key: string) {
  return `curl -X POST ${window.location.origin}/api/v1/events \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -H "Idempotency-Key: order-1001" \\
  -d '{"event_name": "order.created", "payload": {"order_id": 1001, "total": 499}}'`
}

function CreateKeyDialog({ open, onClose, onCreated }: { open: boolean; onClose: () => void; onCreated: (key: CreatedApiKey) => void }) {
  const org = useOrg()
  const [name, setName] = useState('')
  const create = useAction(useCallback((keyName: string) => apiKeysApi.create(org.id, keyName), [org.id]))
  const trimmed = name.trim()
  const tooLong = [...trimmed].length > limits.apiKeyName

  const close = () => {
    if (create.pending) {
      return
    }
    setName('')
    create.reset()
    onClose()
  }

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const key = await create.run(trimmed)
    if (key) {
      setName('')
      onCreated(key)
    }
  }

  return (
    <Dialog open={open} title="Create API key" onClose={close}>
      <form onSubmit={submit} className="space-y-4" noValidate>
        <ErrorAlert error={create.error} />
        <TextField
          label="Name"
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="Production backend"
          hint="A label to recognize where this key is used."
          error={tooLong ? `Name must be at most ${limits.apiKeyName} characters` : undefined}
          autoFocus
        />
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={close} disabled={create.pending}>
            Cancel
          </Button>
          <Button type="submit" loading={create.pending} disabled={!trimmed || tooLong}>
            Create key
          </Button>
        </div>
      </form>
    </Dialog>
  )
}

function NewKeyDialog({ apiKey, onClose }: { apiKey: CreatedApiKey | null; onClose: () => void }) {
  return (
    <Dialog
      open={apiKey !== null}
      title="Copy your new API key"
      size="lg"
      onClose={onClose}
      footer={<Button onClick={onClose}>I have saved it</Button>}
    >
      {apiKey && (
        <div className="space-y-4">
          <Alert tone="warning">This is the only time the full key is shown. Store it somewhere safe.</Alert>
          <div className="flex items-center gap-2">
            <code className="min-w-0 flex-1 truncate rounded-md bg-slate-100 px-3 py-2 font-mono text-xs text-slate-900">{apiKey.key}</code>
            <CopyButton value={apiKey.key} />
          </div>
          <div>
            <div className="mb-2 flex items-center justify-between">
              <p className="text-xs font-medium text-slate-500">Send a test event</p>
              <CopyButton value={exampleRequest(apiKey.key)} label="Copy command" />
            </div>
            <CodeBlock value={exampleRequest(apiKey.key)} />
          </div>
        </div>
      )}
    </Dialog>
  )
}

export function ApiKeysPage() {
  const org = useOrg()
  const isOwner = useIsOwner()
  const query = useQuery(`api-keys|${org.id}`, (signal) => apiKeysApi.list(org.id, signal))
  const [creating, setCreating] = useState(false)
  const [created, setCreated] = useState<CreatedApiKey | null>(null)
  const [revoking, setRevoking] = useState<ApiKey | null>(null)
  const revoke = useAction(useCallback((id: string) => apiKeysApi.revoke(org.id, id).then(() => true), [org.id]))

  const onRevoke = async () => {
    if (revoking && (await revoke.run(revoking.id))) {
      setRevoking(null)
      query.reload()
    }
  }

  const columns: Column<ApiKey>[] = [
    { header: 'Name', cell: (k) => <span className="font-medium text-slate-900">{k.name}</span> },
    { header: 'Key', cell: (k) => <span className="font-mono text-xs text-slate-500">{k.prefix}…</span> },
    { header: 'Status', cell: (k) => (k.revoked_at ? <Badge tone="rose">revoked</Badge> : <Badge tone="emerald">active</Badge>) },
    { header: 'Created', cell: (k) => <RelativeTime iso={k.created_at} /> },
    ...(isOwner
      ? [
          {
            header: '',
            className: 'text-right',
            cell: (k: ApiKey) =>
              !k.revoked_at && (
                <Button
                  variant="secondary"
                  size="sm"
                  onClick={() => {
                    revoke.reset()
                    setRevoking(k)
                  }}
                >
                  Revoke
                </Button>
              ),
          },
        ]
      : []),
  ]

  return (
    <>
      <PageHeader
        title="API keys"
        description="Your applications use API keys to send events to Eventra."
        actions={isOwner && <Button onClick={() => setCreating(true)}>Create API key</Button>}
      />

      <div className="space-y-6">
        <ErrorAlert error={query.error} onRetry={query.reload} />
        <Card flush>
          {!query.data && query.loading ? (
            <LoadingBlock />
          ) : query.data && query.data.length === 0 ? (
            <EmptyState
              title="No API keys yet"
              description={isOwner ? 'Create a key, then send events with it from your application.' : 'Ask an owner of this organization to create one.'}
              action={isOwner && <Button onClick={() => setCreating(true)}>Create API key</Button>}
            />
          ) : (
            query.data && <Table caption="API keys" columns={columns} rows={query.data} rowKey={(k) => k.id} />
          )}
        </Card>

        <Card title="Sending events" description="POST events with your key. Retrying with the same Idempotency-Key never creates a duplicate.">
          <CodeBlock value={exampleRequest('<your API key>')} />
        </Card>
      </div>

      <CreateKeyDialog
        open={creating}
        onClose={() => setCreating(false)}
        onCreated={(key) => {
          setCreating(false)
          setCreated(key)
          query.reload()
        }}
      />
      <NewKeyDialog apiKey={created} onClose={() => setCreated(null)} />
      <ConfirmDialog
        open={revoking !== null}
        title="Revoke API key?"
        message={
          <>
            Requests using <strong className="font-medium text-slate-900">{revoking?.name}</strong> will be rejected immediately. This cannot be undone.
          </>
        }
        confirmLabel="Revoke key"
        pending={revoke.pending}
        error={revoke.error}
        onConfirm={onRevoke}
        onClose={() => setRevoking(null)}
      />
    </>
  )
}
