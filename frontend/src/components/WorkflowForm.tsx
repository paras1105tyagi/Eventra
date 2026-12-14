import { useState, type FormEvent } from 'react'
import { ErrorAlert } from './Alert'
import { Badge } from './Badge'
import { Button } from './Button'
import { Card } from './Card'
import { TextField } from './Field'
import { limits, validateEmail, validateEventName, validateSubject, validateUrl } from '../lib/validation'
import type { ActionType, WorkflowAction, WorkflowInput } from '../lib/types'

interface DraftAction {
  key: number
  type: ActionType
  url: string
  to: string
  subject: string
}

let nextKey = 0

function newDraft(type: ActionType): DraftAction {
  nextKey += 1
  return { key: nextKey, type, url: '', to: '', subject: '' }
}

function toDraft(action: WorkflowAction): DraftAction {
  const draft = newDraft(action.type)
  if (action.type === 'webhook') {
    return { ...draft, url: action.config.url }
  }
  return { ...draft, to: action.config.to, subject: action.config.subject }
}

function toAction(draft: DraftAction): WorkflowAction {
  if (draft.type === 'webhook') {
    return { type: 'webhook', config: { url: draft.url.trim() } }
  }
  return { type: 'email', config: { to: draft.to.trim(), subject: draft.subject.trim() } }
}

type ActionErrors = Partial<Record<'url' | 'to' | 'subject', string>>

function actionErrors(draft: DraftAction): ActionErrors {
  if (draft.type === 'webhook') {
    const url = validateUrl(draft.url.trim())
    return url ? { url } : {}
  }
  const errors: ActionErrors = {}
  const to = validateEmail(draft.to.trim())
  const subject = validateSubject(draft.subject)
  if (to) errors.to = to
  if (subject) errors.subject = subject
  return errors
}

interface WorkflowFormProps {
  initial?: WorkflowInput
  submitLabel: string
  pending: boolean
  error: unknown
  onSubmit: (input: WorkflowInput) => void
  onCancel: () => void
}

export function WorkflowForm({ initial, submitLabel, pending, error, onSubmit, onCancel }: WorkflowFormProps) {
  const [name, setName] = useState(initial?.name ?? '')
  const [eventName, setEventName] = useState(initial?.event_name ?? '')
  const [actions, setActions] = useState<DraftAction[]>(() => initial?.actions.map(toDraft) ?? [newDraft('webhook')])
  const [submitted, setSubmitted] = useState(false)

  const nameError = !name.trim() ? 'Name is required' : [...name.trim()].length > limits.workflowName ? `Name must be at most ${limits.workflowName} characters` : undefined
  const eventError = validateEventName(eventName.trim())
  const errorsByAction = actions.map(actionErrors)
  const actionsError = actions.length === 0 ? 'Add at least one action' : undefined
  const valid = !nameError && !eventError && !actionsError && errorsByAction.every((e) => Object.keys(e).length === 0)

  const update = (key: number, patch: Partial<DraftAction>) => setActions((list) => list.map((a) => (a.key === key ? { ...a, ...patch } : a)))
  const remove = (key: number) => setActions((list) => list.filter((a) => a.key !== key))
  const move = (index: number, delta: number) =>
    setActions((list) => {
      const target = index + delta
      if (target < 0 || target >= list.length) {
        return list
      }
      const next = [...list]
      ;[next[index], next[target]] = [next[target], next[index]]
      return next
    })

  const submit = (event: FormEvent) => {
    event.preventDefault()
    setSubmitted(true)
    if (!valid) {
      return
    }
    onSubmit({ name: name.trim(), event_name: eventName.trim(), actions: actions.map(toAction) })
  }

  const show = (message: string | undefined) => (submitted ? message : undefined)

  return (
    <form onSubmit={submit} noValidate className="space-y-6">
      <ErrorAlert error={error} />

      <Card title="Trigger" description="The workflow runs every time an event with this name arrives.">
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField label="Name" value={name} onChange={(e) => setName(e.target.value)} error={show(nameError)} placeholder="Notify on new orders" />
          <TextField
            label="Event name"
            value={eventName}
            onChange={(e) => setEventName(e.target.value)}
            error={show(eventError)}
            placeholder="order.created"
            className="font-mono"
            hint="Must match the event_name your application sends."
            autoCapitalize="none"
            spellCheck={false}
          />
        </div>
      </Card>

      <Card
        title="Actions"
        description={`Up to ${limits.actions}. All actions run in parallel when the event arrives.`}
        actions={
          <>
            <Button variant="secondary" size="sm" disabled={actions.length >= limits.actions} onClick={() => setActions((l) => [...l, newDraft('webhook')])}>
              + Webhook
            </Button>
            <Button variant="secondary" size="sm" disabled={actions.length >= limits.actions} onClick={() => setActions((l) => [...l, newDraft('email')])}>
              + Email
            </Button>
          </>
        }
        flush
      >
        {actions.length === 0 ? (
          <p className={`px-5 py-8 text-center text-sm ${submitted ? 'text-rose-400' : 'text-slate-400'}`}>Add at least one action.</p>
        ) : (
          <ol className="divide-y divide-slate-800/70">
            {actions.map((action, index) => {
              const errors = errorsByAction[index]
              return (
                <li key={action.key} className="px-5 py-4">
                  <div className="mb-3 flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <span className="grid size-6 place-items-center rounded-full bg-slate-800 text-xs font-semibold text-slate-400">{index + 1}</span>
                      <Badge tone="indigo">{action.type}</Badge>
                    </div>
                    <div className="flex items-center gap-1">
                      <Button variant="ghost" size="sm" onClick={() => move(index, -1)} disabled={index === 0} aria-label={`Move action ${index + 1} up`}>
                        ↑
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => move(index, 1)}
                        disabled={index === actions.length - 1}
                        aria-label={`Move action ${index + 1} down`}
                      >
                        ↓
                      </Button>
                      <Button variant="ghost" size="sm" onClick={() => remove(action.key)} aria-label={`Remove action ${index + 1}`}>
                        Remove
                      </Button>
                    </div>
                  </div>
                  {action.type === 'webhook' ? (
                    <TextField
                      label="Webhook URL"
                      type="url"
                      value={action.url}
                      onChange={(e) => update(action.key, { url: e.target.value })}
                      error={show(errors.url)}
                      placeholder="https://example.com/hooks/orders"
                      hint="Eventra sends a POST with the event as JSON and an Eventra-Delivery-Id header."
                      className="font-mono"
                      spellCheck={false}
                    />
                  ) : (
                    <div className="grid gap-4 sm:grid-cols-2">
                      <TextField
                        label="To"
                        type="email"
                        value={action.to}
                        onChange={(e) => update(action.key, { to: e.target.value })}
                        error={show(errors.to)}
                        placeholder="ops@example.com"
                      />
                      <TextField
                        label="Subject"
                        value={action.subject}
                        onChange={(e) => update(action.key, { subject: e.target.value })}
                        error={show(errors.subject)}
                        placeholder="New order received"
                      />
                    </div>
                  )}
                </li>
              )
            })}
          </ol>
        )}
      </Card>

      <div className="flex justify-end gap-2">
        <Button variant="secondary" onClick={onCancel} disabled={pending}>
          Cancel
        </Button>
        <Button type="submit" loading={pending}>
          {submitLabel}
        </Button>
      </div>
    </form>
  )
}
