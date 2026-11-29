// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { db, resetDb, userData } from '../../mocks/db'
import { setFlags } from '../../mocks/flags'
import { mockFetch } from '../../mocks/server'
import { installDomPolyfills, mountWithProviders, waitFor, type MountedApp } from '../../test/domHarness'
import { setLang } from '../../i18n/lang'
import { IntegrationsSection } from './IntegrationsSection'

setLang('fr', { persist: false })
const text = () => document.body.textContent ?? ''

/**
 * The settings widget is a status line, not a console: it lists what is connected and sends every
 * action to the integrations page (field report — three forms in a settings tab read as noise).
 */
describe('settings — integrations widget', () => {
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

  it('lists only the connected sources, and never a form', async () => {
    const data = userData(1)
    Object.assign(data.integrations.garmin, { connected: false, status: 'disconnected', lastSyncAt: null })
    Object.assign(data.integrations.strava, { connected: true, status: 'ok', athleteName: 'AGuyon', lastSyncAt: '2026-11-28T06:00:00Z' })
    data.coros = { available: true, state: 'disconnected' }
    db().data['1'] = data

    mounted = await mountWithProviders(<IntegrationsSection />)
    await waitFor(() => expect(text()).toContain('Strava'))

    // Connected only: no Garmin row, no COROS row.
    expect(text()).toContain('Strava')
    expect(text()).not.toContain('Garmin Connect')
    expect(text()).not.toContain('COROS')
    // And none of the actions that used to fill the section.
    expect(text()).not.toContain('Configurer la clé')
    expect(text()).not.toContain('Se déconnecter')
    expect(text()).not.toContain('Importer un historique')

    // One way out, to the page that owns the actions.
    const hrefs = [...document.querySelectorAll('a')].map((a) => a.getAttribute('href') ?? '')
    expect(hrefs).toContain('/integrations')
  })

  it('says so plainly when nothing is connected', async () => {
    const data = userData(1)
    Object.assign(data.integrations.garmin, { connected: false, status: 'disconnected', lastSyncAt: null })
    Object.assign(data.integrations.strava, { connected: false, status: 'disconnected', lastSyncAt: null })
    data.coros = { available: true, state: 'disconnected' }
    db().data['1'] = data

    mounted = await mountWithProviders(<IntegrationsSection />)
    await waitFor(() => expect(text()).toContain('Aucune source connectée'))
  })
})
