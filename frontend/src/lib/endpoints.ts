import { request } from './api'
import type {
  ApiKey,
  CreatedApiKey,
  EventDetail,
  EventSummary,
  Execution,
  ExecutionStatus,
  Page,
  OrgStats,
  PlatformStats,
  Session,
  StatsRange,
  User,
  Member,
  Membership,
  Workflow,
  WorkflowInput,
  WorkflowVersion,
} from './types'

const seg = encodeURIComponent

function query(params: Record<string, string | undefined | null>): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value) {
      search.set(key, value)
    }
  }
  const text = search.toString()
  return text ? `?${text}` : ''
}

export const authApi = {
  me: (signal?: AbortSignal) => request<Session>('/auth/me', { signal }),
  login: (email: string, password: string) =>
    request<Session>('/auth/login', { method: 'POST', body: { email, password } }),
  register: (email: string, password: string, organizationName: string) =>
    request<{ user: User; organization: Membership }>('/auth/register', {
      method: 'POST',
      body: { email, password, organization_name: organizationName },
    }),
  logout: () => request<void>('/auth/logout', { method: 'POST' }),
}

export const apiKeysApi = {
  list: (orgId: string, signal?: AbortSignal) =>
    request<{ api_keys: ApiKey[] }>(`/orgs/${seg(orgId)}/api-keys`, { signal }).then((r) => r.api_keys),
  create: (orgId: string, name: string) =>
    request<CreatedApiKey>(`/orgs/${seg(orgId)}/api-keys`, { method: 'POST', body: { name } }),
  revoke: (orgId: string, keyId: string) =>
    request<void>(`/orgs/${seg(orgId)}/api-keys/${seg(keyId)}`, { method: 'DELETE' }),
}

export interface EventFilters {
  eventName?: string
  cursor?: string | null
}

export const eventsApi = {
  list: async (orgId: string, filters: EventFilters, signal?: AbortSignal): Promise<Page<EventSummary>> => {
    const path = `/orgs/${seg(orgId)}/events${query({ event_name: filters.eventName, cursor: filters.cursor })}`
    const r = await request<{ events: EventSummary[]; next_cursor: string | null }>(path, { signal })
    return { items: r.events, nextCursor: r.next_cursor }
  },
  get: (orgId: string, eventId: string, signal?: AbortSignal) =>
    request<EventDetail>(`/orgs/${seg(orgId)}/events/${seg(eventId)}`, { signal }),
}

export const workflowsApi = {
  list: (orgId: string, signal?: AbortSignal) =>
    request<{ workflows: Workflow[] }>(`/orgs/${seg(orgId)}/workflows`, { signal }).then((r) => r.workflows),
  get: (orgId: string, workflowId: string, signal?: AbortSignal) =>
    request<Workflow>(`/orgs/${seg(orgId)}/workflows/${seg(workflowId)}`, { signal }),
  versions: (orgId: string, workflowId: string, signal?: AbortSignal) =>
    request<{ versions: WorkflowVersion[] }>(`/orgs/${seg(orgId)}/workflows/${seg(workflowId)}/versions`, {
      signal,
    }).then((r) => r.versions),
  create: (orgId: string, input: WorkflowInput) =>
    request<Workflow>(`/orgs/${seg(orgId)}/workflows`, { method: 'POST', body: input }),
  update: (orgId: string, workflowId: string, input: WorkflowInput) =>
    request<Workflow>(`/orgs/${seg(orgId)}/workflows/${seg(workflowId)}`, { method: 'PUT', body: input }),
  setEnabled: (orgId: string, workflowId: string, enabled: boolean) =>
    request<Workflow>(`/orgs/${seg(orgId)}/workflows/${seg(workflowId)}`, { method: 'PATCH', body: { enabled } }),
  archive: (orgId: string, workflowId: string) =>
    request<void>(`/orgs/${seg(orgId)}/workflows/${seg(workflowId)}`, { method: 'DELETE' }),
  activate: (orgId: string, workflowId: string, version: number) =>
    request<Workflow>(`/orgs/${seg(orgId)}/workflows/${seg(workflowId)}/versions/${version}/activate`, {
      method: 'POST',
    }),
}

export interface ExecutionFilters {
  status?: ExecutionStatus | ''
  eventId?: string
  cursor?: string | null
}

export const executionsApi = {
  list: async (orgId: string, filters: ExecutionFilters, signal?: AbortSignal): Promise<Page<Execution>> => {
    const path = `/orgs/${seg(orgId)}/executions${query({
      status: filters.status,
      event_id: filters.eventId,
      cursor: filters.cursor,
    })}`
    const r = await request<{ executions: Execution[]; next_cursor: string | null }>(path, { signal })
    return { items: r.executions, nextCursor: r.next_cursor }
  },
  get: (orgId: string, executionId: string, signal?: AbortSignal) =>
    request<Execution>(`/orgs/${seg(orgId)}/executions/${seg(executionId)}`, { signal }),
  retry: (orgId: string, executionId: string) =>
    request<Execution>(`/orgs/${seg(orgId)}/executions/${seg(executionId)}/retry`, { method: 'POST' }),
}

export const statsApi = {
  org: (orgId: string, range: StatsRange, signal?: AbortSignal) =>
    request<OrgStats>(`/orgs/${seg(orgId)}/stats${query({ range })}`, { signal }),
  platform: (range: StatsRange, signal?: AbortSignal) => request<PlatformStats>(`/admin/stats${query({ range })}`, { signal }),
}

export const organizationsApi = {
  members: (orgId: string, signal?: AbortSignal) =>
    request<{ members: Member[] }>(`/orgs/${seg(orgId)}/members`, { signal }).then((r) => r.members),
  rename: (orgId: string, name: string) =>
    request<{ id: string; name: string; created_at: string }>(`/orgs/${seg(orgId)}`, { method: 'PATCH', body: { name } }),
}
