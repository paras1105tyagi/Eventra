import http from 'k6/http'
import { check } from 'k6'

const API = __ENV.API_URL || 'http://localhost:8080'
const RATE = Number(__ENV.RATE || 200)
const DURATION = __ENV.DURATION || '1m'
const HOOK_URL = __ENV.HOOK_URL || ''

export const options = {
  scenarios: {
    ingest: {
      executor: 'constant-arrival-rate',
      rate: RATE,
      timeUnit: '1s',
      duration: DURATION,
      preAllocatedVUs: 50,
      maxVUs: 200,
    },
  },
  thresholds: {
    'http_req_failed{scenario:ingest}': ['rate<0.01'],
    'http_req_duration{scenario:ingest}': ['p(95)<100', 'p(99)<250'],
  },
}

const json = { headers: { 'Content-Type': 'application/json' } }

export function setup() {
  const id = `${Date.now()}-${Math.floor(Math.random() * 1e6)}`
  const reg = http.post(
    `${API}/api/v1/auth/register`,
    JSON.stringify({ email: `load-${id}@loadtest.test`, password: 'load-password-123', organization_name: `Load test ${id}` }),
    json,
  )
  check(reg, { registered: (r) => r.status === 201 }) || fail(`register: ${reg.status} ${reg.body}`)
  const orgId = reg.json('organization.id')
  const login = http.post(`${API}/api/v1/auth/login`, JSON.stringify({ email: `load-${id}@loadtest.test`, password: 'load-password-123' }), json)
  check(login, { 'logged in': (r) => r.status === 200 }) || fail(`login: ${login.status} ${login.body}`)
  const session = Object.entries(login.cookies).map(([name, values]) => `${name}=${values[0].value}`).join('; ')
  const authed = { headers: { 'Content-Type': 'application/json', Cookie: session } }

  const key = http.post(`${API}/api/v1/orgs/${orgId}/api-keys`, JSON.stringify({ name: 'k6' }), authed)
  check(key, { 'key created': (r) => r.status === 201 }) || fail(`api key: ${key.status} ${key.body}`)

  if (HOOK_URL) {
    const wf = http.post(
      `${API}/api/v1/orgs/${orgId}/workflows`,
      JSON.stringify({ name: 'Load test webhook', event_name: 'order.created', actions: [{ type: 'webhook', config: { url: HOOK_URL } }] }),
      authed,
    )
    check(wf, { 'workflow created': (r) => r.status === 201 }) || fail(`workflow: ${wf.status} ${wf.body}`)
  }
  return { key: key.json('key'), orgId }
}

function fail(message) {
  throw new Error(message)
}

export default function (data) {
  const res = http.post(
    `${API}/api/v1/events`,
    JSON.stringify({ event_name: 'order.created', payload: { order_id: Math.floor(Math.random() * 1e9), total: 499, items: [{ sku: 'TSHIRT-M', qty: 2 }] } }),
    { headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${data.key}` }, tags: { name: 'POST /api/v1/events' } },
  )
  check(res, { 'accepted (202)': (r) => r.status === 202 })
}

export function teardown(data) {
  console.log(`organization id: ${data.orgId}`)
}
