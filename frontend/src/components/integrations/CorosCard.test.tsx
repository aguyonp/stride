// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { db, resetDb, userData } from '../../mocks/db'
import { setFlags } from '../../mocks/flags'
import { mockFetch } from '../../mocks/server'
import { clickEl, installDomPolyfills, mountWithProviders, waitFor, type MountedApp } from '../../test/domHarness'
import { setLang } from '../../i18n/lang'
import { CorosCard } from './CorosCard'
import { IntegrationsHub } from '../../views/integrations/IntegrationsHub'

setLang('fr', { persist: false })
const text = () => document.body.textContent ?? ''
const button = (label: string) => [...document.querySelectorAll('button')].find((b) => b.textContent?.includes(label)) ?? null

/**
 * COROS (§25). The card is the only place that talks to `/api/integrations/coros`, and the hub
 * gathers it with the other providers: these tests pin both, and the navigation to COROS is stubbed
 * out (a real one leaves the app).
 */
describe('COROS card', () => {
  let mounted: MountedApp | null = null

  beforeEach(() => {
    installDomPolyfills()
    setFlags([])
    resetDb()
    // Start from the field case: nothing connected yet.
    const data = userData(1)
    data.coros = { available: true, state: 'disconnected' }
    db().data['1'] = data
    vi.stubGlobal('fetch', vi.fn(async (input: string, init?: RequestInit) => mockFetch(String(input), init)))
    // The OAuth step is a full navigation to COROS: nothing to load in jsdom.
    vi.stubGlobal('location', { ...window.location, assign: vi.fn() })
  })

  afterEach(async () => {
    await mounted?.unmount()
    mounted = null
    vi.unstubAllGlobals()
    resetDb()
  })

  it('offers the connection, then the sync once authorised', async () => {
    mounted = await mountWithProviders(<CorosCard />)
    await waitFor(() => expect(text()).toContain('Connecter COROS'))
    // The honest label travels with the card.
    expect(text()).toContain('non vérifié sur un compte réel')

    await clickEl(button('Connecter COROS') as HTMLElement)
    await waitFor(() => expect(text()).toContain('Synchroniser'))
    expect(text()).toContain('Alex D.')
  })

  it('reports what a synchronisation did', async () => {
    mounted = await mountWithProviders(<CorosCard />)
    await waitFor(() => expect(text()).toContain('Connecter COROS'))
    await clickEl(button('Connecter COROS') as HTMLElement)
    await waitFor(() => expect(button('Synchroniser')).not.toBeNull())

    await clickEl(button('Synchroniser') as HTMLElement)
    await waitFor(() => expect(text()).toContain('2 activité(s) importée(s)'))
  })
})

describe('integrations hub', () => {
  let mounted: MountedApp | null = null

  beforeEach(() => {
    installDomPolyfills()
    setFlags([])
    resetDb()
    vi.stubGlobal('fetch', vi.fn(async (input: string, init?: RequestInit) => mockFetch(String(input), init)))
  })

  afterEach(async () => {
    await mounted?.unmount()
    mounted = null
    vi.unstubAllGlobals()
    resetDb()
  })

  it('gathers the sources and the services, with a way into each one', async () => {
    mounted = await mountWithProviders(<IntegrationsHub me={{ id: 1, displayName: 'Alex Démo', role: 'admin', createdAt: '', onboardingCompleted: true }} />)
    await waitFor(() => expect(text()).toContain('Garmin Connect'))

    // Sources: the two historical providers plus COROS, which acts from the card itself.
    for (const label of ['Garmin Connect', 'Strava', 'COROS']) expect(text(), label).toContain(label)
    // Services: every other integration the settings used to hide in a tab.
    for (const label of ['Serveur MCP', 'Notifications', 'Assistant IA', 'Sauvegardes']) expect(text(), label).toContain(label)

    // The links carry the hash the settings page scrolls on, never a query it ignores.
    const hrefs = [...document.querySelectorAll('a')].map((a) => a.getAttribute('href') ?? '')
    expect(hrefs).toContain('/settings#integrations')
    expect(hrefs).toContain('/settings#mcp')
    expect(hrefs).toContain('/settings#notifications')
    expect(hrefs).toContain('/settings#ia')
    expect(hrefs).toContain('/settings#sauvegarde')
  })
})

describe('integrations hub, as a user', () => {
  let mounted: MountedApp | null = null

  beforeEach(() => {
    installDomPolyfills()
    setFlags([])
    resetDb()
    vi.stubGlobal('fetch', vi.fn(async (input: string, init?: RequestInit) => mockFetch(String(input), init)))
  })

  afterEach(async () => {
    await mounted?.unmount()
    mounted = null
    vi.unstubAllGlobals()
    resetDb()
  })

  it('hides the administrator sections', async () => {
    mounted = await mountWithProviders(<IntegrationsHub me={{ id: 2, displayName: 'Sam', role: 'user', createdAt: '', onboardingCompleted: true }} />)
    await waitFor(() => expect(text()).toContain('Garmin Connect'))
    // A user has no backups tab: the hub must not send them to a page they cannot open.
    expect(text()).not.toContain('Sauvegardes')
    expect([...document.querySelectorAll('a')].map((a) => a.getAttribute('href'))).not.toContain('/settings#sauvegarde')
  })
})
