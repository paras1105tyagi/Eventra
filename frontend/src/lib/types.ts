export type Role = 'owner' | 'member'

export interface User {
  id: string
  email: string
  created_at: string
}

export interface Membership {
  id: string
  name: string
  role: Role
  created_at: string
}

export interface Session {
  user: User
  organizations: Membership[]
}

export interface ApiKey {
  id: string
  name: string
  prefix: string
  created_at: string
  revoked_at: string | null
}

export interface CreatedApiKey extends ApiKey {
  key: string
}

export interface EventSummary {
  id: string
  event_name: string
  idempotency_key?: string
  received_at: string
}

export interface EventDetail extends EventSummary {
  payload: unknown
}

export interface WebhookConfig {
  url: string
}

export interface EmailConfig {
  to: string
  subject: string
}

export type WorkflowAction =
  | { type: 'webhook'; config: WebhookConfig }
  | { type: 'email'; config: EmailConfig }

export type ActionType = WorkflowAction['type']

export interface WorkflowVersion {
  id: string
  version: number
  event_name: string
  actions: WorkflowAction[]
  created_by: string | null
  created_at: string
}

export interface Workflow {
  id: string
  name: string
  enabled: boolean
  active_version: WorkflowVersion
  created_at: string
  updated_at: string
}

export interface WorkflowInput {
  name: string
  event_name: string
  actions: WorkflowAction[]
}

export type ExecutionStatus = 'running' | 'succeeded' | 'failed'

export type ActionRunStatus = 'pending' | 'running' | 'succeeded' | 'failed'

export interface ActionAttempt {
  attempt: number
  status: 'succeeded' | 'failed'
  error: string | null
  started_at: string
  finished_at: string
}

export interface ActionRun {
  id: string
  position: number
  type: string
  config: Record<string, unknown>
  status: ActionRunStatus
  attempts: number
  max_attempts: number
  next_attempt_at: string | null
  last_error: string | null
  created_at: string
  finished_at: string | null
  history: ActionAttempt[]
}

export interface Execution {
  id: string
  event_id: string
  event_name: string
  workflow_id: string
  workflow_name: string
  workflow_version: number
  status: ExecutionStatus
  created_at: string
  finished_at: string | null
  action_runs?: ActionRun[]
}

export interface Page<T> {
  items: T[]
  nextCursor: string | null
}
