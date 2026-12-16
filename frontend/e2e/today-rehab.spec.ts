import { expect, test } from '@playwright/test'

test('today shows the daily rehab summary from the day rehab endpoint', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('stride.lang', 'fr'))
  await page.goto('/')
  await page.getByRole('button', { name: /Cette semaine/ }).click()
  const block = page.locator('section[aria-label="Rééducation"]')
  await expect(block).toBeVisible()
  await expect(block).toContainText('Check-in · Soir')
  await expect(block).toContainText('Fatigue 4/10')
  await expect(block).toContainText('Sommeil 7/10')
  await expect(block).toContainText('Assis prolongé')
  await expect(block).toContainText('Rotule / Genou (SFP) · Gauche')
  await expect(block).toContainText('Douleur 3/10')
  await expect(block).toContainText('Séance de rééducation')
  await expect(block).toContainText('Partielle')
  await expect(block).toContainText('Bien senti')
})
