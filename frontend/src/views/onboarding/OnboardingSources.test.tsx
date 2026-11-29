// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { resetDb, userData } from '../../mocks/db'
import { setFlags } from '../../mocks/flags'
import { mockFetch } from '../../mocks/server'
import { clickEl, installDomPolyfills, mountWithProviders, waitFor, type MountedApp } from '../../test/domHarness'
import { setLang } from '../../i18n/lang'
import type { Me } from '../../api/types'
import OnboardingView from './OnboardingView'

setLang('fr', { persist: false })
const text = () => document.body.textContent ?? ''
const byText = (label: string) => [...document.querySelectorAll('button, label')].find((b) => b.textContent?.includes(label)) ?? null

const ME: Me = { id: 1, displayName: 'Alex Démo', role: 'user', createdAt: '', onboardingCompleted: false }

/**
 * The sources step (issue #154): the user ticks what they own — Garmin, Strava **and COROS** — and
 * each ticked source shows its own connection right there. One step instead of one step per
 * provider, and COROS is no longer invisible.
 */
describe('onboarding — sources', () => {
  let mounted: MountedApp | null = null

  beforeEach(async () => {
    installDomPolyfills()
    setFlags([])
    resetDb()
    // Nothing connected: the checkboxes must start empty.
    const data = userData(1)
    Object.assign(data.integrations.garmin, { connected: false, status: 'disconnected' })
    Object.assign(data.integrations.strava, { connected: false, status: 'disconnected' })
    data.coros = { available: true, state: 'disconnected' }
    ;(await import('../../mocks/db')).db().data['1'] = data
    vi.stubGlobal('fetch', vi.fn(async (input: string, init?: RequestInit) => mockFetch(String(input), init)))
    vi.stubGlobal('location', { ...window.location, assign: vi.fn() })
  })

  afterEach(async () => {
    await mounted?.unmount()
    mounted = null
    vi.unstubAllGlobals()
    resetDb()
  })

  it('offers the three sources as checkboxes and reveals the connection of the ticked one', async () => {
    mounted = await mountWithProviders(<OnboardingView me={ME} />)
    await waitFor(() => expect(byText('Passer')).not.toBeNull())

    // Step 0 → step 1 without filling anything: the whole onboarding is skippable.
    await clickEl(byText('Passer') as HTMLElement)
    await waitFor(() => expect(text()).toContain('Tes sources'))

    const boxes = [...document.querySelectorAll('input[type="checkbox"]')] as HTMLInputElement[]
    expect(boxes).toHaveLength(3)
    expect(boxes.every((b) => !b.checked)).toBe(true)
    for (const label of ['Garmin Connect', 'Strava', 'COROS']) expect(text(), label).toContain(label)

    // Ticking COROS reveals its own action, and nothing else.
    const corosBox = boxes[2]
    await clickEl(corosBox)
    await waitFor(() => expect(text()).toContain('Connecter COROS'))
    expect(text()).not.toContain('Clé Personal API Garmin')

    // Ticking Garmin brings its key form, without hiding COROS.
    await clickEl(boxes[0])
    await waitFor(() => expect(text()).toContain('Clé Personal API Garmin'))
    expect(text()).toContain('Connecter COROS')
  })
})
