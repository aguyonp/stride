import { expect, test, type Locator, type Page } from '@playwright/test'
import { assertNoConsoleErrors, trackConsoleErrors } from './helpers'

test.use({ viewport: { width: 1440, height: 1000 } })

async function dragHandleTo(page: Page, handle: Locator, target: Locator) {
  const hb = await handle.boundingBox()
  const tb = await target.boundingBox()
  expect(hb).not.toBeNull()
  expect(tb).not.toBeNull()
  await page.mouse.move(hb!.x + hb!.width / 2, hb!.y + hb!.height / 2)
  await page.mouse.down()
  await page.mouse.move(hb!.x + hb!.width / 2 + 12, hb!.y + hb!.height / 2 + 8, { steps: 3 })
  await page.mouse.move(tb!.x + tb!.width / 2, tb!.y + Math.min(90, tb!.height / 2), { steps: 12 })
  await page.waitForTimeout(80)
  await page.mouse.up()
}

test('moves, copies and swaps sessions by drag-and-drop, with undo', async ({ page }) => {
  const errors = trackConsoleErrors(page)
  await page.goto('/plan')

  const days = page.locator('section[data-week-day]:visible')
  const handle = days.getByRole('button', { name: 'Move Run/Walk 4×10′', exact: true })
  await expect(handle).toBeVisible()
  const sourceDate = await handle.evaluate((el) => el.closest('[data-week-day]')?.getAttribute('data-week-day'))
  const targetId = await page.evaluate((src) => {
    const card = Array.from(document.querySelectorAll<HTMLElement>('section[data-week-day] [data-week-session-id]')).find(
      (el) => el.closest('[data-week-day]')?.getAttribute('data-week-day') !== src,
    )
    return card?.getAttribute('data-week-session-id') ?? ''
  }, sourceDate)
  expect(targetId).not.toBe('')
  const targetCard = days.locator(`[data-week-session-id="${targetId}"]`).first()
  await expect(targetCard).toBeVisible()
  const targetTitle = (await targetCard.locator('h3').innerText()).trim()
  const targetDate = await targetCard.evaluate((el) => el.closest('[data-week-day]')?.getAttribute('data-week-day'))
  expect(sourceDate).not.toBe(targetDate)
  const source = page.locator(`section[data-week-day="${sourceDate}"]:visible`)
  const target = page.locator(`section[data-week-day="${targetDate}"]:visible`)
  const planned = (day: Locator, title: string) => day.locator('[data-week-session-id]').filter({ hasText: title })

  // Move to the target day.
  await dragHandleTo(page, handle, target)
  await expect(page.getByText(/Session moved to/)).toBeVisible()
  await expect(planned(target, 'Run/Walk 4×10′')).toHaveCount(1)
  await expect(planned(source, 'Run/Walk 4×10′')).toHaveCount(0)
  await page.getByRole('button', { name: 'Undo', exact: true }).click()
  await expect(planned(source, 'Run/Walk 4×10′')).toHaveCount(1)
  await expect(planned(target, 'Run/Walk 4×10′')).toHaveCount(0)

  // Copy on the same target day, then undo.
  await page.getByRole('radio', { name: 'Copy', exact: true }).click()
  await dragHandleTo(page, source.getByRole('button', { name: 'Move Run/Walk 4×10′', exact: true }), target)
  await expect(page.getByText(/Session copied to/)).toBeVisible()
  await expect(planned(source, 'Run/Walk 4×10′')).toHaveCount(1)
  await expect(planned(target, 'Run/Walk 4×10′')).toHaveCount(1)
  await page.getByRole('button', { name: 'Undo', exact: true }).click()
  await expect(planned(target, 'Run/Walk 4×10′')).toHaveCount(0)

  // Swap with a session on another day.
  await page.getByRole('radio', { name: 'Swap', exact: true }).click()
  const swapTarget = planned(target, targetTitle).first()
  await dragHandleTo(page, source.getByRole('button', { name: 'Move Run/Walk 4×10′', exact: true }), swapTarget)
  await expect(page.getByText('Sessions swapped', { exact: true })).toBeVisible()
  await expect(planned(source, targetTitle)).toHaveCount(1)
  await expect(planned(target, 'Run/Walk 4×10′')).toHaveCount(1)
  await page.getByRole('button', { name: 'Undo', exact: true }).click()
  await expect(planned(source, 'Run/Walk 4×10′')).toHaveCount(1)
  await expect(planned(target, targetTitle)).toHaveCount(1)
  await expect(planned(target, 'Run/Walk 4×10′')).toHaveCount(0)

  assertNoConsoleErrors(errors)
})

test.describe('desktop layout and ghost tracking', () => {
  test.use({ viewport: { width: 1680, height: 1000 } })

  test('cards stay inside day columns and the drag ghost follows the pointer', async ({ page }) => {
    const errors = trackConsoleErrors(page)
    await page.goto('/plan')
    const days = page.locator('section[data-week-day]:visible')
    await expect(days.first()).toBeVisible()

    const overflowing = () =>
      page.evaluate(() => {
        const out: string[] = []
        for (const sec of Array.from(document.querySelectorAll<HTMLElement>('section[data-week-day]')).filter((s) => s.getBoundingClientRect().width > 0)) {
          const sr = sec.getBoundingClientRect()
          for (const card of Array.from(sec.querySelectorAll<HTMLElement>('[data-week-session-id]'))) {
            const r = card.getBoundingClientRect()
            if (r.left < sr.left - 1 || r.right > sr.right + 1 || r.bottom > sr.bottom + 1) out.push(`${card.textContent?.slice(0, 24)} ${Math.round(r.left - sr.left)}/${Math.round(sr.right - r.right)}`)
          }
        }
        return out
      })
    expect(await overflowing()).toEqual([])
    await page.setViewportSize({ width: 1280, height: 1000 })
    await page.waitForTimeout(100)
    expect(await overflowing()).toEqual([])
    await page.setViewportSize({ width: 1680, height: 1000 })
    await page.waitForTimeout(100)

    const handle = days.getByRole('button', { name: 'Move Run/Walk 4×10′', exact: true }).first()
    await expect(handle).toBeVisible()
    expect(await handle.getAttribute('title')).toBeNull()
    const hb = (await handle.boundingBox())!
    await page.mouse.move(hb.x + hb.width / 2, hb.y + hb.height / 2)
    await page.mouse.down()
    await page.mouse.move(hb.x + hb.width / 2 + 12, hb.y + hb.height / 2 + 8, { steps: 3 })

    await page.mouse.move(480, 500)
    await page.waitForTimeout(60)
    const ghost = page.locator('[data-drag-ghost]')
    await expect(ghost).toBeVisible()
    expect(await ghost.evaluate((el) => el.parentElement === document.body)).toBe(true)
    const g1 = (await ghost.boundingBox())!
    expect(g1.x).toBeGreaterThan(480)
    expect(g1.x + g1.width).toBeLessThanOrEqual(1680)
    expect(g1.y).toBeGreaterThan(500)

    await page.mouse.move(740, 560, { steps: 4 })
    await page.waitForTimeout(60)
    const g2 = (await ghost.boundingBox())!
    expect(g2.x - g1.x).toBeGreaterThan(240)
    expect(g2.x - g1.x).toBeLessThan(280)
    expect(g2.y - g1.y).toBeGreaterThan(40)
    expect(g2.y - g1.y).toBeLessThan(80)
    await page.mouse.move(4, 500)
    await page.mouse.up()
    await expect(ghost).toHaveCount(0)
    assertNoConsoleErrors(errors)
  })
})

test.describe('mobile long press', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })

  test('moves a session after a long press on its handle', async ({ page }) => {
    const errors = trackConsoleErrors(page)
    await page.goto('/plan')
    const days = page.locator('section[data-week-day]:visible')
    const handle = days.getByRole('button', { name: 'Move Renforcement excentrique', exact: true })
    await expect(handle).toBeVisible()
    const sourceDate = await handle.evaluate((el) => el.closest('[data-week-day]')?.getAttribute('data-week-day'))
    const dates = await days.evaluateAll((els) => els.map((el) => el.getAttribute('data-week-day') ?? ''))
    expect(dates).toContain(sourceDate)
    const prevDate = dates[dates.indexOf(sourceDate ?? '') - 1]
    const target = page.locator(`section[data-week-day="${prevDate}"]:visible`)
    await handle.evaluate((el) => el.scrollIntoView({ block: 'center' }))
    const hb = await handle.boundingBox()
    const tb = await target.boundingBox()
    expect(hb).not.toBeNull()
    expect(tb).not.toBeNull()
    const tx = tb!.x + tb!.width / 2
    const ty = Math.min(760, Math.max(150, tb!.y + 60))
    expect(ty).toBeGreaterThan(tb!.y)
    expect(ty).toBeLessThan(tb!.y + tb!.height)

    // Synthetic pointer events exercise the real long-press timer and drop-target lookup
    // (CDP touch emulation does not emit pointerdown for a stationary touchStart here).
    await handle.dispatchEvent('pointerdown', {
      pointerType: 'touch',
      button: 0,
      pointerId: 7,
      isPrimary: true,
      clientX: hb!.x + hb!.width / 2,
      clientY: hb!.y + hb!.height / 2,
      bubbles: true,
      cancelable: true,
    })
    await page.waitForTimeout(420)
    await page.evaluate(
      ([x, y]) => {
        window.dispatchEvent(new PointerEvent('pointermove', { pointerType: 'touch', pointerId: 7, clientX: x, clientY: y, bubbles: true, cancelable: true }))
      },
      [tx, ty],
    )
    await page.waitForTimeout(60)
    await page.evaluate(
      ([x, y]) => {
        window.dispatchEvent(new PointerEvent('pointerup', { pointerType: 'touch', pointerId: 7, clientX: x, clientY: y, bubbles: true, cancelable: true }))
      },
      [tx, ty],
    )
    await expect(page.getByText(/Session moved to/)).toBeVisible()
    await expect(page.locator(`section[data-week-day="${prevDate}"]:visible [data-week-session-id]`).filter({ hasText: 'Renforcement excentrique' })).toHaveCount(1)
    assertNoConsoleErrors(errors)
  })
})

test('keyboard pick-up, arrow to next day and drop moves a session', async ({ page }) => {
  const errors = trackConsoleErrors(page)
  await page.goto('/plan')
  const days = page.locator('section[data-week-day]:visible')
  const handle = days.getByRole('button', { name: 'Move Run/Walk 5×8′', exact: true })
  await expect(handle).toBeVisible()
  const sourceDate = await handle.evaluate((el) => el.closest('[data-week-day]')?.getAttribute('data-week-day'))
  const dates = await days.evaluateAll((els) => els.map((el) => el.getAttribute('data-week-day') ?? ''))
  const nextDate = dates[dates.indexOf(sourceDate ?? '') + 1]
  await handle.focus()
  await page.keyboard.press('Space')
  await expect(page.locator('[aria-live="assertive"]')).toContainText('picked up')
  await page.keyboard.press('ArrowRight')
  await page.keyboard.press('Enter')
  await expect(page.getByText(/Session moved to/)).toBeVisible()
  await expect(page.locator(`section[data-week-day="${nextDate}"]:visible [data-week-session-id]`).filter({ hasText: 'Run/Walk 5×8′' })).toHaveCount(1)
  assertNoConsoleErrors(errors)
})
