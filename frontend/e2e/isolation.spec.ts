import { expect, test } from '@playwright/test'
import { register, uniqueName } from './helpers.ts'

test('a company cannot open another company or the platform admin dashboard', async ({ browser }) => {
  const first = await browser.newPage()
  const second = await browser.newPage({ storageState: { cookies: [], origins: [] } })
  const a = uniqueName('alpha')
  const b = uniqueName('beta')

  await register(first, `${a}@e2e.test`, `E2E ${a}`)
  const alphaOrg = new URL(first.url()).pathname

  await register(second, `${b}@e2e.test`, `E2E ${b}`)
  await second.goto(alphaOrg)
  await expect(second.getByRole('heading', { name: 'Not found' })).toBeVisible()

  const orgId = alphaOrg.split('/').pop()
  for (const path of [`/api/v1/orgs/${orgId}/events`, `/api/v1/orgs/${orgId}/stats`]) {
    const res = await second.request.get(path)
    expect(res.status(), path).toBe(404)
  }

  await second.goto('/admin')
  await expect(second.getByRole('heading', { name: 'Not found' })).toBeVisible()
  expect((await second.request.get('/api/v1/admin/stats')).status()).toBe(404)
})
