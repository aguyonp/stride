import { expect, test } from '@playwright/test'
import { assertNoConsoleErrors, trackConsoleErrors } from './helpers'

const BASE = 'http://localhost:4173'

test('Today cockpit is the landing page and opens quick check-in', async ({ page }) => {
  const errors = trackConsoleErrors(page)
  await page.goto('/')

  await expect(page).toHaveTitle('Today · Stride')
  const nav = page.getByRole('navigation', { name: 'Main navigation' })
  await expect(nav.getByRole('link', { name: 'Today', exact: true })).toHaveAttribute('aria-current', 'page')
  await expect(page.getByRole('heading', { name: 'Hello, Alex Démo', level: 1 })).toBeVisible()

  // The daily content is directly on the landing page, no accordion to open.
  await expect(page.getByText('Planned vs actual', { exact: true })).toBeVisible()
  await expect(page.locator('section[aria-label="Rehab"]')).toBeVisible()
  await expect(page.getByText('Next action', { exact: true })).toBeVisible()
  await expect(page.getByText('Recent sessions', { exact: true })).toBeVisible()

  // Quick check-in opens the existing form in the Today card.
  await page.locator('main header').getByRole('button', { name: /Check-in|Edit/ }).click()
  await expect(page.getByRole('button', { name: 'Save', exact: true })).toBeVisible()
  await expect(page.getByLabel('Morning note')).toBeVisible()

  // The sessions view keeps the existing dashboard and its dedicated highlight.
  await page.locator('main header').getByRole('link', { name: 'All sessions', exact: true }).click()
  await expect(page).toHaveURL(BASE + '/sessions')
  await expect(page).toHaveTitle(/· Stride$/)
  await expect(nav.getByRole('link', { name: 'Sessions', exact: true })).toHaveAttribute('aria-current', 'page')
  await expect(page.getByRole('button', { name: 'Change', exact: true })).toBeVisible()

  assertNoConsoleErrors(errors)
})

test('Today cockpit keeps the next action above the daily card on mobile', async ({ page }) => {
  const errors = trackConsoleErrors(page)
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/')

  await expect(page.getByRole('heading', { name: 'Hello, Alex Démo', level: 1 })).toBeVisible()
  const next = page.locator('section[aria-label="Next action"]')
  const planned = page.getByText('Planned vs actual', { exact: true })
  await expect(next).toBeVisible()
  await expect(planned).toBeVisible()
  const nextBox = await next.boundingBox()
  const plannedBox = await planned.boundingBox()
  expect(nextBox).not.toBeNull()
  expect(plannedBox).not.toBeNull()
  expect(nextBox!.y).toBeLessThan(plannedBox!.y)

  const dock = page.locator('nav.bottom-dock')
  await expect(dock.getByRole('link', { name: 'Today', exact: true })).toHaveAttribute('aria-current', 'page')
  await expect(dock.getByRole('link', { name: 'Sessions', exact: true })).toHaveCount(0)
  await expect(page.locator('main header').getByRole('link', { name: 'All sessions', exact: true })).toBeVisible()

  assertNoConsoleErrors(errors)
})
