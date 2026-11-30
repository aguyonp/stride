import { expect, test } from '@playwright/test'
import { assertNoConsoleErrors, trackConsoleErrors } from './helpers'

test('Settings groups every section without losing deep links', async ({ page }) => {
  const errors = trackConsoleErrors(page)
  await page.goto('/settings')
  const nav = page.getByRole('navigation', { name: 'Settings sections' })

  for (const group of ['Account & profile', 'Integrations & data', 'Security', 'Automations']) {
    await expect(nav.getByText(group, { exact: true })).toBeVisible()
  }
  const sections = ['Profile & thresholds', 'Appearance & language', 'Integrations', 'AI', 'Notifications', 'Shoes', 'Passkeys', 'Recovery codes', 'MCP server', 'Backup', 'Recovery import', 'Account']
  for (const label of sections) {
    await expect(nav.getByRole('link', { name: label })).toBeVisible()
  }

  await nav.getByRole('link', { name: 'Recovery codes' }).click()
  await expect(page).toHaveURL(/#recovery$/)
  assertNoConsoleErrors(errors)
})

test('Mobile View all sheet lists the same sections', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/settings')
  await page.getByRole('button', { name: 'View all' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByText('All sections', { exact: true })).toBeVisible()
  for (const label of ['Profile & thresholds', 'Integrations', 'Passkeys', 'Notifications', 'Account']) {
    await expect(dialog.getByRole('link', { name: label })).toBeVisible()
  }
  await dialog.getByRole('link', { name: 'Passkeys' }).click()
  await expect(page).toHaveURL(/#passkeys$/)
})

test('Admin uses a hierarchical sidebar on desktop', async ({ page }) => {
  await page.goto('/admin?tab=overview')
  const nav = page.getByRole('navigation', { name: 'Administration sections' })
  for (const group of ['Operations', 'Shares & feedback', 'Server']) {
    await expect(nav.getByRole('paragraph').filter({ hasText: group })).toBeVisible()
  }
  const tabs = ['Overview', 'Users', 'Jobs', 'Invitations', 'Shares', 'Feedback', 'Providers', 'MCP', 'Instance', 'Logs', 'Maintenance', 'Backups & S3']
  for (const label of tabs) {
    await expect(nav.getByRole('button').filter({ hasText: label })).toBeVisible()
  }
  const boxes = await nav.getByRole('button').evaluateAll((els) => els.map((el) => el.getBoundingClientRect().toJSON()))
  for (let i = 1; i < boxes.length; i++) {
    expect(boxes[i].top).toBeGreaterThanOrEqual(boxes[i - 1].bottom - 1)
  }
  await expect(nav.getByRole('paragraph').filter({ hasText: 'Server' })).toHaveJSProperty('tagName', 'P')
})

test('Admin group selector keeps mobile navigation compact', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/admin?tab=overview')
  const nav = page.getByRole('navigation', { name: 'Administration sections' })
  for (const group of ['Ops', 'Shares', 'Server']) {
    await expect(nav.getByRole('button', { name: group, exact: true })).toBeVisible()
  }
  await nav.getByRole('button', { name: 'Server', exact: true }).click()
  await expect(nav.getByRole('button').filter({ hasText: 'Backups & S3' })).toBeVisible()
})

test('Command palette navigates directly to grouped destinations', async ({ page }) => {
  await page.goto('/')
  await page.locator('a[href="/settings"]').first().waitFor()
  await page.keyboard.press('Control+k')
  const palette = page.getByRole('dialog')
  await palette.getByRole('combobox').fill('Recovery codes')
  const option = palette.getByRole('option').filter({ hasText: 'Recovery codes' }).first()
  await expect(option).toBeVisible()
  await option.click()
  await expect(page).toHaveURL(/#recovery$/)
})

test('Planning keeps the primary action and groups the generative ones', async ({ page }) => {
  await page.goto('/plan')
  await expect(page.getByRole('button', { name: 'Plan a session', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Planning assistant' }).click()
  await expect(page.getByRole('menuitem', { name: 'Generate' })).toBeVisible()
  await expect(page.getByRole('menuitem', { name: 'Disruption' })).toBeVisible()
  await page.getByRole('menuitem', { name: 'Generate' }).click()
  await expect(page.getByText('Generate a plan', { exact: true })).toBeVisible()
})
