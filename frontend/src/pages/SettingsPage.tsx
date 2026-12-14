import { useCallback, useState, type FormEvent } from 'react'
import { useIsOwner, useOrg } from '../auth/OrgContext'
import { useAuth } from '../auth/useAuth'
import { Alert, ErrorAlert } from '../components/Alert'
import { Badge } from '../components/Badge'
import { Button } from '../components/Button'
import { Card } from '../components/Card'
import { TextField } from '../components/Field'
import { PageHeader } from '../components/PageHeader'
import { LoadingBlock } from '../components/Spinner'
import { Table, type Column } from '../components/Table'
import { RelativeTime } from '../components/Time'
import { organizationsApi } from '../lib/endpoints'
import { useAction, useQuery } from '../lib/hooks'
import type { Member } from '../lib/types'
import { limits } from '../lib/validation'

const columns: Column<Member>[] = [
  { header: 'Email', cell: (m) => <span className="font-medium text-slate-100">{m.email}</span> },
  { header: 'Role', cell: (m) => <Badge tone={m.role === 'owner' ? 'indigo' : 'slate'}>{m.role}</Badge> },
  { header: 'Joined', cell: (m) => <RelativeTime iso={m.joined_at} /> },
]

function RenameForm() {
  const org = useOrg()
  const { renameOrganization } = useAuth()
  const [name, setName] = useState(org.name)
  const [saved, setSaved] = useState(false)
  const rename = useAction(useCallback((value: string) => organizationsApi.rename(org.id, value), [org.id]))
  const trimmed = name.trim()
  const tooLong = [...trimmed].length > limits.organizationName

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setSaved(false)
    const updated = await rename.run(trimmed)
    if (updated) {
      renameOrganization(updated.id, updated.name)
      setName(updated.name)
      setSaved(true)
    }
  }

  return (
    <form onSubmit={submit} className="max-w-md space-y-4" noValidate>
      <ErrorAlert error={rename.error} />
      {saved && <Alert tone="success">Organization renamed.</Alert>}
      <TextField
        label="Organization name"
        value={name}
        onChange={(e) => {
          setName(e.target.value)
          setSaved(false)
        }}
        error={tooLong ? `Name must be at most ${limits.organizationName} characters` : undefined}
      />
      <Button type="submit" loading={rename.pending} disabled={!trimmed || tooLong || trimmed === org.name}>
        Save name
      </Button>
    </form>
  )
}

export function SettingsPage() {
  const org = useOrg()
  const isOwner = useIsOwner()
  const members = useQuery(`members|${org.id}`, (signal) => organizationsApi.members(org.id, signal))

  return (
    <>
      <PageHeader title="Settings" description="Your organization's name and who has access to it." />
      <div className="space-y-6">
        <Card title="Organization" description={isOwner ? 'Only owners can change the name.' : undefined}>
          {isOwner ? (
            <RenameForm />
          ) : (
            <p className="text-sm text-slate-300">
              <span className="text-slate-400">Name: </span>
              {org.name}
              <span className="block pt-1 text-slate-400">Only owners can rename the organization.</span>
            </p>
          )}
        </Card>

        <Card title="Members" description="People who can sign in to this organization." flush>
          <ErrorAlert error={members.error} onRetry={members.reload} />
          {!members.data ? <LoadingBlock /> : <Table caption="Members" columns={columns} rows={members.data} rowKey={(m) => m.user_id} />}
        </Card>
      </div>
    </>
  )
}
