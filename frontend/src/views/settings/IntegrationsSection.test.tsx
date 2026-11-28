// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { db, resetDb, userData } from '../../mocks/db'
import { setFlags } from '../../mocks/flags'
import { mockFetch } from '../../mocks/server'
import { clickEl, installDomPolyfills, mountWithProviders, waitFor, type MountedApp } from '../../test/domHarness'
import { setLang } from '../../i18n/lang'
import { IntegrationsSection } from './IntegrationsSection'

// These tests assert the French UI copy.
setLang('fr', { persist: false })

const text = () => document.body.textContent ?? ''
const btn = (label: string) => [...document.querySelectorAll('button')].find((b) => b.textContent?.includes(label)) ?? null

/**
 * The Garmin bridge is an independent path (§23, #147): it signs in with the user's own account, so
 * its setup must be reachable even when the Personal API key is not configured. It used to live
 * inside the « connected » branch and was invisible otherwise.
 */
describe('IntegrationsSection — pont Garmin', () => {
  let mounted: MountedApp | null = null

  beforeEach(() => {
    installDomPolyfills()
    setFlags([])
    resetDb()
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: string, init?: RequestInit) => mockFetch(String(input), init)),
    )
  })

  afterEach(async () => {
    await mounted?.unmount()
    mounted = null
    vi.unstubAllGlobals()
    resetDb()
  })

  it('offers the bridge setup even without a Garmin API key', async () => {
    const data = userData(1)
    Object.assign(data.integrations.garmin, { connected: false, status: 'disconnected', keyHint: null, tokenExpiresAt: null, lastError: null })
    db().data['1'] = data
    db().garminBridgeEnabled = true

    mounted = await mountWithProviders(<IntegrationsSection me={{ id: 1, displayName: 'Alex Démo', role: 'admin', createdAt: '', onboardingCompleted: true }} />)
    // …and the bridge is still offered, with its warning and its setup button.
    await waitFor(() => expect(text()).toContain('Activer le pont'))
    expect(text()).toContain('Envoi de séances (expérimental)')
    expect(text()).toContain('non officiel, instable')
  })

  it('keeps the Personal API key steps behind a button', async () => {
    // The four steps and the key field used to fill the whole card: the connection screen read like
    // a manual (field report). They now live in a dialog, opened on demand.
    const data = userData(1)
    Object.assign(data.integrations.garmin, { connected: false, status: 'disconnected', keyHint: null, tokenExpiresAt: null, lastError: null })
    db().data['1'] = data

    mounted = await mountWithProviders(<IntegrationsSection me={{ id: 1, displayName: 'Alex Démo', role: 'admin', createdAt: '', onboardingCompleted: true }} />)
    await waitFor(() => expect(text()).toContain('Configurer la clé Personal API'))
    // Nothing heavy before the click: no numbered guide, no key field.
    expect(text()).not.toContain('rubrique « Personal API Key »')
    expect(document.querySelector('input[type="password"]')).toBeNull()

    await clickEl(btn('Configurer la clé Personal API') as HTMLElement)
    await waitFor(() => expect(text()).toContain('rubrique « Personal API Key »'))
    expect(document.querySelector('dialog[open]')).not.toBeNull()
  })

  it('puts the experimental bridge after the stable reading setup', async () => {
    // Field report: an experimental feature above the stable one reads backwards.
    const data = userData(1)
    Object.assign(data.integrations.garmin, { connected: false, status: 'disconnected', keyHint: null, tokenExpiresAt: null, lastError: null })
    db().data['1'] = data
    db().garminBridgeEnabled = true

    mounted = await mountWithProviders(<IntegrationsSection me={{ id: 1, displayName: 'Alex Démo', role: 'admin', createdAt: '', onboardingCompleted: true }} />)
    await waitFor(() => expect(text()).toContain('Lecture des activités'))
    await waitFor(() => expect(text()).toContain('Envoi de séances (expérimental)'))
    const read = text().indexOf('Lecture des activités')
    const bridge = text().indexOf('Envoi de séances (expérimental)')
    expect(read).toBeGreaterThan(0)
    expect(bridge).toBeGreaterThan(read)
  })

  it('hides the bridge card when the administrator has not opened it, and says why to an admin', async () => {
    db().garminBridgeEnabled = false
    mounted = await mountWithProviders(<IntegrationsSection me={{ id: 1, displayName: 'Alex Démo', role: 'admin', createdAt: '', onboardingCompleted: true }} />)
    // Let both queries answer before asserting absence: the section first renders its skeleton.
    await waitFor(() => expect(text()).toContain('Garmin Connect'))
    await new Promise((r) => setTimeout(r, 300))
    // No card, no consent, no form — but the administrator is told where the switch is.
    expect(text()).not.toContain('Activer le pont')
    expect(text()).toContain('désactivé sur cette instance')
    expect(text()).toContain('Admin › Instance')
  })

  it('says nothing at all about the bridge to a user', async () => {
    db().garminBridgeEnabled = false
    mounted = await mountWithProviders(<IntegrationsSection me={{ id: 2, displayName: 'Sam', role: 'user', createdAt: '', onboardingCompleted: true }} />)
    await waitFor(() => expect(text()).toContain('Garmin Connect'))
    await new Promise((r) => setTimeout(r, 300))
    expect(text()).not.toContain('Envoi de séances')
  })
})
