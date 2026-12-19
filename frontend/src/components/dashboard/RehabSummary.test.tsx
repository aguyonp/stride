// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest'
import type { RehabStatus } from '../../api/types'
import { mountWithProviders, type MountedApp } from '../../test/domHarness'
import { setLang } from '../../i18n/lang'
import { RehabSummary, pickSessionFeedback } from './RehabSummary'

setLang('fr', { persist: false })

const base = (over: Partial<RehabStatus> = {}): RehabStatus => ({
  date: '2026-12-16',
  generatedAt: '2026-12-16T18:00:00Z',
  freshness: { source: 'db', updatedAt: '2026-12-16T18:00:00Z' },
  health: { mode: 'tracking', zones: [{ zone: 'knee_pfps', side: 'left' }], focusArea: 'knee_pfps', updatedAt: null },
  checkin: null,
  recentPain: [],
  recentSessions: [],
  todayPlanned: [],
  ...over,
})

describe('RehabSummary', () => {
  let mounted: MountedApp | null = null
  afterEach(async () => {
    await mounted?.unmount()
    mounted = null
  })

  it('shows the structured check-in, today pain and session feedback', async () => {
    const status = base({
      checkin: {
        date: '2026-12-16',
        trainingReadiness: 70,
        readinessStatus: 'Modérée',
        note: 'Bonne journée',
        moment: 'evening',
        fatigue: 4,
        sleepQuality: 7,
        hiddenLoad: ['prolonged_sitting', 'unrecorded_bike'],
        updatedAt: '2026-12-16T18:00:00Z',
      },
      recentPain: [{ id: 1, date: '2026-12-16', activityId: null, activityName: null, zone: 'knee_pfps', zoneLabel: 'Rotule / Genou (SFP)', side: 'left', painScore: 3, coldNextDayScore: null, note: '', createdAt: '2026-12-16T18:00:00Z', updatedAt: '2026-12-16T18:00:00Z' }],
      recentSessions: [{
        activity: { id: 12, date: '2026-12-16', name: 'Footing tranquille' } as RehabStatus['recentSessions'][number]['activity'],
        notes: { painDuring: 3, note: 'Bien senti', feedbackStatus: 'partial' } as RehabStatus['recentSessions'][number]['notes'],
        load: 42,
      }],
      todayPlanned: [{
        id: 20,
        date: '2026-12-16',
        sport: 'run',
        title: 'Footing 30 min',
        targetDurationS: null,
        targetDistanceM: null,
        targetPaceMinSecPerKm: null,
        targetPaceMaxSecPerKm: null,
        targetCadenceSpm: null,
        instructions: '',
        match: { plannedId: 20, activityId: 12, status: 'partial', durationDeltaPct: null, distanceDeltaPct: null, paceDeltaSecPerKm: null, cadenceDeltaSpm: null, summary: '' },
        steps: [],
        source: 'manual',
        garmin: { status: 'none', workoutId: null, pushedAt: null, error: null },
      }],
    })
    mounted = await mountWithProviders(<RehabSummary status={status} />)
    const text = mounted.container.textContent ?? ''
    for (const expected of ['Rééducation', 'Check-in · Soir', 'Fatigue 4/10', 'Sommeil 7/10', 'Assis prolongé', 'Vélo non enregistré', 'Rotule / Genou (SFP) · Gauche', 'Douleur 3/10', 'Footing 30 min', 'Partielle', 'Pendant la séance : 3/10', 'Bien senti']) {
      expect(text).toContain(expected)
    }
  })

  it('shows planned-only feedback and hides the block when there is no rehab context or data', async () => {
    const missed = base({
      health: { mode: 'tracking', zones: [], focusArea: 'none', updatedAt: null },
      todayPlanned: [{
        id: 21,
        date: '2026-12-16',
        sport: 'mobility',
        title: 'Mobilité genou',
        targetDurationS: null,
        targetDistanceM: null,
        targetPaceMinSecPerKm: null,
        targetPaceMaxSecPerKm: null,
        targetCadenceSpm: null,
        instructions: '',
        match: null,
        steps: [],
        source: 'manual',
        garmin: { status: 'none', workoutId: null, pushedAt: null, error: null },
        feedbackStatus: 'missed',
        feedbackNote: 'Douleur trop forte',
      }],
    })
    expect(pickSessionFeedback(missed)).toEqual({ title: 'Mobilité genou', status: 'missed', painDuring: null, painCold: null, note: 'Douleur trop forte' })
    mounted = await mountWithProviders(<RehabSummary status={missed} />)
    const text = mounted.container.textContent ?? ''
    expect(text).toContain('Mobilité genou')
    expect(text).toContain('Manquée')
    expect(text).toContain('Douleur trop forte')
    await mounted.unmount()
    mounted = await mountWithProviders(<RehabSummary status={base({ health: { mode: 'performance', zones: [], focusArea: 'none', updatedAt: null } })} />)
    expect(mounted.container.textContent).toBe('')
  })

  it('shows a planned-only done session with during and cold pain', async () => {
    const done = base({
      health: { mode: 'tracking', zones: [], focusArea: 'none', updatedAt: null },
      todayPlanned: [{
        id: 22,
        date: '2026-12-16',
        sport: 'strength',
        title: 'Renfo SFP – Isométrie & Hanches',
        targetDurationS: 900,
        targetDistanceM: null,
        targetPaceMinSecPerKm: null,
        targetPaceMaxSecPerKm: null,
        targetCadenceSpm: null,
        instructions: '',
        match: { plannedId: 22, activityId: null, status: 'done', durationDeltaPct: null, distanceDeltaPct: null, paceDeltaSecPerKm: null, cadenceDeltaSpm: null, summary: 'Séance réalisée (retour manuel)' },
        steps: [],
        source: 'manual',
        garmin: { status: 'none', workoutId: null, pushedAt: null, error: null },
        feedbackStatus: 'done',
        feedbackNote: 'Pont fessier gauche difficile.',
        feedbackPainDuring: 0,
        feedbackPainCold: 1.5,
      }],
    })
    expect(pickSessionFeedback(done)).toEqual({ title: 'Renfo SFP – Isométrie & Hanches', status: 'done', painDuring: 0, painCold: 1.5, note: 'Pont fessier gauche difficile.' })
    mounted = await mountWithProviders(<RehabSummary status={done} />)
    const text = mounted.container.textContent ?? ''
    expect(text).toContain('Renfo SFP – Isométrie & Hanches')
    expect(text).toContain('Réalisée')
    expect(text).toContain('Pendant la séance : 0/10')
    expect(text).toContain('À froid : 1,5/10')
    expect(text).toContain('Pont fessier gauche difficile.')
  })
})
