import { useCallback } from 'react'
import { useNavigate, useParams } from 'react-router'
import { useIsOwner, useOrg, useOrgPath } from '../auth/OrgContext'
import { Alert, ErrorAlert } from '../components/Alert'
import { PageHeader } from '../components/PageHeader'
import { LoadingBlock } from '../components/Spinner'
import { WorkflowForm } from '../components/WorkflowForm'
import { ApiError } from '../lib/api'
import { workflowsApi } from '../lib/endpoints'
import { useAction, useQuery } from '../lib/hooks'
import type { WorkflowInput } from '../lib/types'
import { NotFound } from './NotFound'

function OwnerOnly() {
  return <Alert tone="warning">Only owners of this organization can create or change workflows.</Alert>
}

export function NewWorkflowPage() {
  const org = useOrg()
  const orgPath = useOrgPath()
  const isOwner = useIsOwner()
  const navigate = useNavigate()
  const create = useAction(useCallback((input: WorkflowInput) => workflowsApi.create(org.id, input), [org.id]))

  const submit = async (input: WorkflowInput) => {
    const workflow = await create.run(input)
    if (workflow) {
      navigate(orgPath(`/workflows/${workflow.id}`), { replace: true })
    }
  }

  return (
    <>
      <PageHeader title="New workflow" back={{ label: 'Workflows', to: orgPath('/workflows') }} />
      {isOwner ? (
        <WorkflowForm submitLabel="Create workflow" pending={create.pending} error={create.error} onSubmit={submit} onCancel={() => navigate(orgPath('/workflows'))} />
      ) : (
        <OwnerOnly />
      )}
    </>
  )
}

export function EditWorkflowPage() {
  const { workflowId = '' } = useParams()
  const org = useOrg()
  const orgPath = useOrgPath()
  const isOwner = useIsOwner()
  const navigate = useNavigate()
  const query = useQuery(`workflow|${org.id}|${workflowId}`, (signal) => workflowsApi.get(org.id, workflowId, signal))
  const save = useAction(useCallback((input: WorkflowInput) => workflowsApi.update(org.id, workflowId, input), [org.id, workflowId]))
  const detailPath = orgPath(`/workflows/${workflowId}`)

  if (query.error instanceof ApiError && query.error.status === 404) {
    return <NotFound message="This workflow does not exist in this organization." />
  }

  const submit = async (input: WorkflowInput) => {
    if (await save.run(input)) {
      navigate(detailPath, { replace: true })
    }
  }

  const workflow = query.data
  return (
    <>
      <PageHeader
        title={workflow ? `Edit ${workflow.name}` : 'Edit workflow'}
        description="Saving creates a new version and makes it active. Earlier versions stay available for rollback."
        back={{ label: workflow?.name ?? 'Workflow', to: detailPath }}
      />
      <ErrorAlert error={query.error} onRetry={query.reload} />
      {!isOwner ? (
        <OwnerOnly />
      ) : !workflow ? (
        query.loading && <LoadingBlock />
      ) : (
        <WorkflowForm
          key={workflow.active_version.id}
          initial={{ name: workflow.name, event_name: workflow.active_version.event_name, actions: workflow.active_version.actions }}
          submitLabel="Save as new version"
          pending={save.pending}
          error={save.error}
          onSubmit={submit}
          onCancel={() => navigate(detailPath)}
        />
      )}
    </>
  )
}
