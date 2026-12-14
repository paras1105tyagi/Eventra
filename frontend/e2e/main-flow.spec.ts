import { expect, test } from '@playwright/test'
import { openSection, register, startWebhookReceiver, uniqueName } from './helpers.ts'

let receiver: Awaited<ReturnType<typeof startWebhookReceiver>>

test.beforeEach(async () => {
  receiver = await startWebhookReceiver()
})

test.afterEach(async () => {
  await receiver.close()
})

test('a new company sends an event and its workflow delivers the webhook', async ({ page }) => {
  const name = uniqueName('shop')

  await register(page, `${name}@e2e.test`, `E2E ${name}`)
  await expect(page.getByRole('heading', { name: `E2E ${name}`, level: 1 })).toBeVisible()

  await openSection(page, 'API keys')
  await page.getByRole('button', { name: 'Create API key' }).first().click()
  await page.getByLabel('Name', { exact: true }).fill('Checkout service')
  await page.getByRole('button', { name: 'Create key' }).click()
  const apiKey = (await page.getByRole('dialog', { name: 'Copy your new API key' }).locator('code').first().textContent())?.trim() ?? ''
  expect(apiKey).toMatch(/^eventra_/)
  await page.getByRole('button', { name: 'I have saved it' }).click()
  await expect(page.getByRole('cell', { name: 'Checkout service' })).toBeVisible()

  await openSection(page, 'Workflows')
  await page.getByRole('link', { name: 'New workflow' }).first().click()
  await page.getByLabel('Name', { exact: true }).fill('Notify warehouse')
  await page.getByLabel('Event name').fill('order.created')
  await page.getByLabel('Webhook URL').fill(receiver.url)
  await page.getByRole('button', { name: 'Create workflow' }).click()
  await expect(page).toHaveURL(/\/workflows\/[0-9a-f-]{36}$/)

  const response = await page.request.post('/api/v1/events', {
    headers: { Authorization: `Bearer ${apiKey}`, 'Idempotency-Key': `order-${name}` },
    data: { event_name: 'order.created', payload: { order_id: 4242, total: 499 } },
  })
  expect(response.status()).toBe(202)

  await openSection(page, 'Events')
  await page.getByRole('link', { name: 'order.created' }).first().click()
  await expect(page.getByText('"order_id": 4242')).toBeVisible()
  await expect(page.getByText('succeeded').first()).toBeVisible({ timeout: 30_000 })

  expect(receiver.bodies).toHaveLength(1)
  expect(JSON.parse(receiver.bodies[0]).payload).toEqual({ order_id: 4242, total: 499 })

  const retry = await page.request.post('/api/v1/events', {
    headers: { Authorization: `Bearer ${apiKey}`, 'Idempotency-Key': `order-${name}` },
    data: { event_name: 'order.created', payload: { order_id: 4242, total: 499 } },
  })
  expect(retry.status()).toBe(200)
})
