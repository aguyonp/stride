import { expect, test } from '@playwright/test'
import { assertNoConsoleErrors, trackConsoleErrors } from './helpers'

test('express session feedback is saved from the session card and shown there', async ({ page }) => {
  const errors = trackConsoleErrors(page)
  await page.goto('/sessions')
  await expect(page.getByRole('button', { name: 'Change', exact: true })).toBeVisible()
  await page.getByRole('button', { name: /^(Log how I felt|Edit)$/ }).first().click()

  await expect(page.getByText('Session feedback', { exact: true })).toBeVisible()
  await expect(page.getByText('Session status', { exact: true })).toBeVisible()
  await expect(page.getByText('During the run', { exact: true })).toBeVisible()
  await expect(page.getByText('Next morning (D+1)', { exact: true })).toBeVisible()

  await page.getByRole('radio', { name: 'Partial', exact: true }).click()
  await page.getByLabel('Free note').fill('Séance écourtée e2e')
  await page.getByRole('button', { name: 'Save feedback', exact: true }).click()
  await expect(page.getByText('Session feedback saved', { exact: true })).toBeVisible()
  await expect(page.getByText('Save feedback', { exact: true })).toBeHidden()

  await expect(page.getByText('Séance écourtée e2e')).toBeVisible()
  await expect(page.getByText('Partial', { exact: true }).first()).toBeVisible()
  assertNoConsoleErrors(errors)
})

test('planned strength session is closed as done with pain values from the planning drawer', async ({ page }) => {
  const errors = trackConsoleErrors(page)
  await page.goto('/plan')
  await page.getByRole('button', { name: 'Renforcement excentrique', exact: true }).first().click()
  await page.getByRole('button', { name: 'Session feedback', exact: true }).click()
  await expect(page.getByText('Planned session feedback', { exact: true })).toBeVisible()
  await page.getByRole('radio', { name: 'Done', exact: true }).click()
  await page.getByRole('button', { name: 'During the session: increase by 0.5' }).click()
  await page.getByRole('button', { name: 'Cold / after the session: increase by 0.5' }).click()
  await page.getByLabel('Free note').fill('Renfo terminé, pont fessier gauche difficile.')
  await page.getByRole('button', { name: 'Save feedback', exact: true }).click()
  await expect(page.getByText('Session feedback saved', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Renforcement excentrique', exact: true }).first()).toBeVisible()
  await expect(page.getByText('Pain 0/10 during · 0/10 cold').first()).toBeVisible()
  await expect(page.getByText('Renfo terminé, pont fessier gauche difficile.').first()).toBeVisible()
  assertNoConsoleErrors(errors)
})

test('Today quick action opens the express session feedback sheet', async ({ page }) => {
  const errors = trackConsoleErrors(page)
  await page.goto('/')
  await page.locator('main header').getByRole('button', { name: 'How it felt', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Session feedback', exact: true })).toBeVisible()
  await expect(page.getByText('Session status', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Detailed entry', exact: true })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByText('Save feedback', { exact: true })).toBeHidden()
  assertNoConsoleErrors(errors)
})
