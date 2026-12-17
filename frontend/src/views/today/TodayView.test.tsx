// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { DayView, Me } from '../../api/types'
import { resetDb } from '../../mocks/db'
import { setFlags } from '../../mocks/flags'
import { mockFetch } from '../../mocks/server'
import { clickEl, installDomPolyfills, mountWithProviders, setInputValue, waitFor, type MountedApp } from '../../test/domHarness'
import { TodayView } from './TodayView'
import { setLang } from '../../i18n/lang'

// These tests assert the French UI copy.
setLang('fr', { persist: false })

const me = { id: 1, displayName: 'Alex Démo', role: 'admin' } as Me

describe('TodayView cockpit', () => {
  let mounted: MountedApp | null = null
  let calls: string[] = []

  beforeEach(() => {
    installDomPolyfills()
    setFlags([])
    resetDb()
    calls = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: string, init?: RequestInit) => {
        calls.push(`${init?.method ?? 'GET'} ${String(input)}`)
        return mockFetch(String(input), init)
      }),
    )
  })

  afterEach(async () => {
    await mounted?.unmount()
    mounted = null
    vi.unstubAllGlobals()
    resetDb()
  })

  it('renders the daily cockpit on / from the real day, rehab and activities endpoints', async () => {
    mounted = await mountWithProviders(<TodayView me={me} />, '/')
    await waitFor(() => expect(mounted!.container.textContent).toContain('Bonjour, Alex Démo'))

    expect(document.title).toBe("Aujourd’hui · Stride")
    await waitFor(() => {
      const text = mounted!.container.textContent ?? ''
      expect(text).toContain('Prochaine action')
      expect(text).toContain('Rééducation')
      expect(text).toContain('Dernières séances')
    })
    expect(mounted.container.querySelector('#today-checkin')).not.toBeNull()
    expect(calls.some((c) => /^GET \/api\/days\/\d{4}-\d{2}-\d{2}$/.test(c))).toBe(true)
    expect(calls.some((c) => /^GET \/api\/days\/\d{4}-\d{2}-\d{2}\/rehab$/.test(c))).toBe(true)
    expect(calls.some((c) => c.startsWith('GET /api/activities'))).toBe(true)
  })

  it('opens the quick check-in and saves it through the day check-in endpoint', async () => {
    mounted = await mountWithProviders(<TodayView me={me} />, '/')
    await waitFor(() => expect(mounted!.container.textContent).toContain('Bonjour, Alex Démo'))
    const date = calls.find((c) => /^GET \/api\/days\/\d{4}-\d{2}-\d{2}$/.test(c))!.split('/').pop()!

    const quick = Array.from(mounted.container.querySelectorAll<HTMLButtonElement>('header button')).find((b) => /Check-in|Modifier/.test(b.textContent ?? ''))
    expect(quick).toBeTruthy()
    await clickEl(quick!)
    await waitFor(() => expect(Array.from(mounted!.container.querySelectorAll('button')).some((b) => b.textContent?.trim() === 'Enregistrer')).toBe(true))

    const score = mounted.container.querySelector<HTMLInputElement>('input[type="number"]')
    expect(score).not.toBeNull()
    await setInputValue(score!, '80')
    const save = Array.from(mounted.container.querySelectorAll<HTMLButtonElement>('button')).find((b) => b.textContent?.trim() === 'Enregistrer')
    await clickEl(save!)
    await waitFor(() => expect(calls.some((c) => c === `PUT /api/days/${date}/checkin`)).toBe(true))

    const res = await mockFetch(`/api/days/${date}`, { method: 'GET' })
    const day = (await res.json()) as DayView
    expect(day.checkin?.trainingReadiness).toBe(80)
  })
})
