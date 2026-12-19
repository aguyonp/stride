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

  it('closes a planned strength session without an activity, with done status, pain values and a later correction', async () => {
    const target = { id: 401, date: '2026-12-19', title: 'Renfo SFP – Isométrie & Hanches' }
    const plan = (await (await mockFetch('/api/plan', { method: 'GET' })).json()) as { id: number; title: string; date: string }[]
    expect(plan.every((p) => p.id !== target.id)).toBe(true)
    const created = await mockFetch('/api/plan', { method: 'POST', headers: { 'X-Stride-CSRF': '1' }, body: JSON.stringify({ date: target.date, sport: 'strength', title: target.title, targetDurationS: 900 }) })
    const row = (await created.json()) as { id: number; date: string; title: string }
    target.id = row.id
    mounted = await mountWithProviders(
      <>
        <button type="button" onClick={() => ui.openFeelingForPlan({ plannedId: target.id, title: target.title, date: target.date })}>
          open planned
        </button>
        <FeelingSheet />
      </>,
    )
    await clickEl(mounted.container.querySelector('button'))
    await waitFor(() => expect(document.body.textContent).toContain('Retour sur la séance planifiée'))
    await waitFor(() => expect(document.querySelectorAll('[role="radio"]').length).toBeGreaterThan(0))

    const done = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="radio"]')).find((b) => b.textContent?.trim() === 'Réalisée')
    expect(done).toBeTruthy()
    await clickEl(done!)
    const plusDuring = document.querySelector<HTMLButtonElement>('button[aria-label^="Pendant la séance : augmenter"]')
    const plusCold = document.querySelector<HTMLButtonElement>('button[aria-label^="À froid / après la séance : augmenter"]')
    expect(plusDuring).not.toBeNull()
    expect(plusCold).not.toBeNull()
    await clickEl(plusDuring!)
    await clickEl(plusCold!)
    await setInputValue(document.querySelector<HTMLTextAreaElement>('textarea')!, 'Pont fessier unilatéral gauche très dur, tremblements à la fin.')
    const save = Array.from(document.querySelectorAll<HTMLButtonElement>('button')).find((b) => b.textContent?.trim() === 'Enregistrer le retour')
    await clickEl(save!)
    await waitFor(() => expect(calls.some((c) => c === `PUT /api/plan/${target.id}/feedback`)).toBe(true))
    await waitFor(() => expect(document.body.textContent).toContain('Retour de séance enregistré'))

    const updated = (await (await mockFetch('/api/plan', { method: 'GET' })).json()) as { id: number; feedbackStatus?: string; feedbackNote?: string; feedbackPainDuring?: number; feedbackPainCold?: number; match?: { status: string; activityId: number | null } }[]
    const saved = updated.find((p) => p.id === target.id)
    expect(saved?.feedbackStatus).toBe('done')
    expect(saved?.feedbackPainDuring).toBe(0)
    expect(saved?.feedbackPainCold).toBe(0)
    expect(saved?.feedbackNote).toBe('Pont fessier unilatéral gauche très dur, tremblements à la fin.')
    expect(saved?.match?.status).toBe('done')
    expect(saved?.match?.activityId ?? null).toBeNull()

    // Reopening the sheet shows the saved values and a correction updates them in place.
    await mounted.unmount()
    mounted = null
    ui.reset()
    mounted = await mountWithProviders(
      <>
        <button
          type="button"
          onClick={() =>
            ui.openFeelingForPlan({
              plannedId: target.id,
              title: target.title,
              date: target.date,
              feedbackStatus: saved?.feedbackStatus,
              feedbackNote: saved?.feedbackNote,
              feedbackPainDuring: saved?.feedbackPainDuring,
              feedbackPainCold: saved?.feedbackPainCold,
            })
          }
        >
          reopen planned
        </button>
        <FeelingSheet />
      </>,
    )
    await clickEl(mounted.container.querySelector('button'))
    await waitFor(() => expect(document.querySelector('textarea')).not.toBeNull())
    expect(document.querySelector<HTMLTextAreaElement>('textarea')?.value).toBe('Pont fessier unilatéral gauche très dur, tremblements à la fin.')
    expect(Array.from(document.querySelectorAll<HTMLButtonElement>('[role="radio"]')).find((b) => b.textContent?.trim() === 'Réalisée')?.getAttribute('aria-checked')).toBe('true')
    await setInputValue(document.querySelector<HTMLTextAreaElement>('textarea')!, 'Correction : douleur légère à froid.')
    const save2 = Array.from(document.querySelectorAll<HTMLButtonElement>('button')).find((b) => b.textContent?.trim() === 'Enregistrer le retour')
    await clickEl(save2!)
    await waitFor(() => expect(calls.filter((c) => c === `PUT /api/plan/${target.id}/feedback`).length).toBe(2))
    await waitFor(() => expect(document.body.textContent).toContain('Retour de séance enregistré'))
    const corrected = (await (await mockFetch('/api/plan', { method: 'GET' })).json()) as { id: number; feedbackNote?: string; feedbackPainDuring?: number; feedbackPainCold?: number }[]
    const after = corrected.find((p) => p.id === target.id)
    expect(after?.feedbackNote).toBe('Correction : douleur légère à froid.')
    expect(after?.feedbackPainDuring).toBe(0)
    expect(after?.feedbackPainCold).toBe(0)
  })
})
