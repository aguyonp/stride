// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { resetDb } from '../../mocks/db'
import { setFlags } from '../../mocks/flags'
import { mockFetch } from '../../mocks/server'
import { clickEl, installDomPolyfills, mountWithProviders, setInputValue, waitFor, type MountedApp } from '../../test/domHarness'
import { ui } from '../../state/ui'
import { FeelingSheet } from './FeelingSheet'
import { setLang } from '../../i18n/lang'

// These tests assert the French UI copy.
setLang('fr', { persist: false })

describe('Session feedback express', () => {
  let mounted: MountedApp | null = null
  let calls: string[] = []

  beforeEach(() => {
    installDomPolyfills()
    setFlags([])
    resetDb()
    ui.reset()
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
    ui.reset()
    vi.unstubAllGlobals()
    resetDb()
  })

  const open = () => (
    <button type="button" onClick={ui.openFeeling}>
      open
    </button>
  )

  it('saves status, RPE, note and re-reads the activity feedback', async () => {
    const list = (await (await mockFetch('/api/activities?limit=1', { method: 'GET' })).json()) as { items: { id: number }[] }
    const id = list.items[0].id
    ui.selectActivity(id)
    mounted = await mountWithProviders(
      <>
        {open()}
        <FeelingSheet />
      </>,
    )
    await clickEl(mounted.container.querySelector('button'))
    await waitFor(() => expect(document.body.textContent).toContain('Statut de la séance'))
    await waitFor(() => expect(document.querySelectorAll('[role="radio"]').length).toBeGreaterThan(0))

    const partial = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="radio"]')).find((b) => b.textContent?.trim() === 'Partielle')
    expect(partial).toBeTruthy()
    await clickEl(partial!)
    const rpe = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="radio"]')).find((b) => b.textContent?.trim() === '5')
    await clickEl(rpe!)
    const note = document.querySelector<HTMLTextAreaElement>('textarea')
    expect(note).not.toBeNull()
    await setInputValue(note!, 'Séance écourtée, genou sensible')
    const save = Array.from(document.querySelectorAll<HTMLButtonElement>('button')).find((b) => b.textContent?.trim() === 'Enregistrer le retour')
    expect(save).toBeTruthy()
    await clickEl(save!)
    await waitFor(() => expect(calls.some((c) => c === `PUT /api/activities/${id}/feedback`)).toBe(true))
    await waitFor(() => expect(document.body.textContent).toContain('Retour de séance enregistré'))

    const view = (await (await mockFetch(`/api/activities/${id}`, { method: 'GET' })).json()) as { notes: { feedbackStatus?: string; note: string; rpe: number | null } }
    expect(view.notes.feedbackStatus).toBe('partial')
    expect(view.notes.note).toBe('Séance écourtée, genou sensible')
    expect(view.notes.rpe).toBe(5)
  })

  it('saves planned-session feedback without a realized activity', async () => {
    const plan = (await (await mockFetch('/api/plan', { method: 'GET' })).json()) as { id: number; title: string; date: string }[]
    const target = plan[0]
    mounted = await mountWithProviders(
      <>
        <button type="button" onClick={() => ui.openFeelingForPlan({ plannedId: target.id, title: target.title, date: target.date })}>
          open plan
        </button>
        <FeelingSheet />
      </>,
    )
    await clickEl(mounted.container.querySelector('button'))
    await waitFor(() => expect(document.body.textContent).toContain('Retour sur la séance planifiée'))
    await waitFor(() => expect(document.querySelector('textarea')).not.toBeNull())

    const note = document.querySelector<HTMLTextAreaElement>('textarea')
    expect(note).not.toBeNull()
    await setInputValue(note!, 'Douleur, séance non faite')
    const save = Array.from(document.querySelectorAll<HTMLButtonElement>('button')).find((b) => b.textContent?.trim() === 'Enregistrer le retour')
    await clickEl(save!)
    await waitFor(() => expect(calls.some((c) => c === `PUT /api/plan/${target.id}/feedback`)).toBe(true))
    await waitFor(() => expect(document.body.textContent).toContain('Retour de séance enregistré'))

    const updated = (await (await mockFetch('/api/plan', { method: 'GET' })).json()) as { id: number; feedbackStatus?: string; feedbackNote?: string }[]
    const row = updated.find((p) => p.id === target.id)
    expect(row?.feedbackStatus).toBe('missed')
    expect(row?.feedbackNote).toBe('Douleur, séance non faite')
  })
})
