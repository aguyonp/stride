import { expect, test } from '@playwright/test'

// The integrations hub (§25): every source and service on one page, and COROS acting from its card.
test('gathers the providers and syncs COROS from the hub', async ({ page }) => {
  await page.goto('/integrations')

  await expect(page.getByRole('heading', { name: 'Integrations', level: 1 })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Training sources' })).toBeVisible()

  // Third-party connections only: no internal settings tab (backups, MCP, AI) has a card here.
  for (const name of ['Garmin Connect', 'Strava', 'COROS']) {
    await expect(page.getByText(name, { exact: true }).first(), name).toBeVisible()
  }
  for (const name of ['MCP server', 'Notifications', 'AI assistant', 'Backups']) {
    await expect(page.getByText(name, { exact: true }), name).toHaveCount(0)
  }

  // The hub owns the actions: nothing sends the user back to a settings section.
  await expect(page.locator('main a[href^="/settings"]')).toHaveCount(0)
  await expect(page.getByRole('heading', { name: 'Experimental' })).toBeVisible()

  // COROS is connected in the demo account: a sync reports what it imported.
  await page.getByRole('button', { name: 'Sync now' }).first().click()
  await expect(page.getByText('2 activité(s) importée(s)').first()).toBeVisible()
})
