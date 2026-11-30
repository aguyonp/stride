import { expect, test } from '@playwright/test'

type Box = { x: number; y: number; width: number; height: number }

function intersects(a: Box, b: Box): boolean {
  return !(a.x + a.width <= b.x || b.x + b.width <= a.x || a.y + a.height <= b.y || b.y + b.height <= a.y)
}

test('today badge never overlaps day card actions', async ({ page }) => {
  await page.goto('/plan')
  const card = page.locator('section[aria-label*="today"]').first()
  const badge = card.getByText('Today', { exact: true })
  const add = card.getByRole('button', { name: /Plan a session on/ })
  const more = card.getByRole('button', { name: /More actions/ })

  await expect(badge).toBeVisible()
  const badgeBox = await badge.boundingBox()
  const addBox = await add.boundingBox()
  const moreBox = await more.boundingBox()
  expect(badgeBox).not.toBeNull()
  expect(addBox).not.toBeNull()
  expect(moreBox).not.toBeNull()
  expect(intersects(badgeBox!, addBox!)).toBe(false)
  expect(intersects(badgeBox!, moreBox!)).toBe(false)
  expect(intersects(addBox!, moreBox!)).toBe(false)
})
