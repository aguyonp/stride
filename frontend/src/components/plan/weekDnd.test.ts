import { describe, expect, it } from 'vitest'
import type { PlannedSession, WeekPlan } from '../../api/types'
import { applyDropOptimistic, conflictsFor, plannedCopyInput, type ConflictInput, type DropRequest } from './weekDnd'

const session = (id: number, date: string, title: string, extra: Partial<PlannedSession> = {}): PlannedSession => ({
  id,
  date,
  sport: 'run',
  title,
  targetDurationS: 1800,
  targetDistanceM: 5000,
  targetPaceMinSecPerKm: null,
  targetPaceMaxSecPerKm: null,
  targetCadenceSpm: null,
  instructions: 'Consignes',
  match: null,
  steps: [],
  source: 'manual',
  garmin: { status: 'none', workoutId: null, pushedAt: null, error: null },
  ...extra,
})

const week = (): WeekPlan => ({
  weekStart: '2026-12-14',
  days: [
    { date: '2026-12-14', planned: [session(1, '2026-12-14', 'Footing A')], done: [] },
    { date: '2026-12-15', planned: [], done: [] },
    { date: '2026-12-16', planned: [session(2, '2026-12-16', 'Fractionné B')], done: [] },
    { date: '2026-12-17', planned: [], done: [] },
    { date: '2026-12-18', planned: [], done: [] },
    { date: '2026-12-19', planned: [], done: [] },
    { date: '2026-12-20', planned: [], done: [] },
  ],
  totals: { plannedDurationS: 3600, doneDurationS: 0, plannedDistanceM: 10000, doneDistanceM: 0, sessionsPlanned: 2, sessionsDone: 0 },
})

const input = (over: Partial<ConflictInput> = {}): ConflictInput => ({
  mode: 'move',
  session: session(1, '2026-12-14', 'Footing A'),
  sourceDate: '2026-12-14',
  targetDate: '2026-12-15',
  targetSession: null,
  targetHasEvent: false,
  targetPlannedCount: 0,
  today: '2026-12-17',
  ...over,
})

describe('weekDnd helpers', () => {
  it('flags same-day moves, invalid swaps, past dates, events, done sessions and crowded days', () => {
    expect(conflictsFor(input({ targetDate: '2026-12-14' }))).toEqual(['sameDay'])
    expect(conflictsFor(input({ mode: 'swap', targetSession: null }))).toEqual(['noSwapTarget'])
    expect(conflictsFor(input({ targetDate: '2026-12-16', today: '2026-12-17', targetPlannedCount: 1 }))).toEqual(['past', 'crowded'])
    expect(conflictsFor(input({ targetDate: '2026-12-18', targetHasEvent: true, targetPlannedCount: 1 }))).toEqual(['event', 'crowded'])
    expect(conflictsFor(input({ targetDate: '2026-12-18', session: session(1, '2026-12-14', 'Footing A', { match: { plannedId: 1, activityId: 10, status: 'done', durationDeltaPct: null, distanceDeltaPct: null, paceDeltaSecPerKm: null, cadenceDeltaSpm: null, summary: '' } }) }))).toEqual(['done'])
    // Copying on the same day stays allowed; conflicts are warnings, not blocks.
    expect(conflictsFor(input({ mode: 'copy', targetDate: '2026-12-14' }))).toEqual([])
  })

  it('applies optimistic move, copy and swap, and builds a create payload without read-only fields', () => {
    const base = week()
    const source = base.days[0].planned[0]
    const target = base.days[2].planned[0]
    const moved = applyDropOptimistic(base, { session: source, sourceDate: '2026-12-14', targetDate: '2026-12-15', targetSession: null, mode: 'move', conflicts: [] } as DropRequest)
    expect(moved.days[0].planned).toEqual([])
    expect(moved.days[1].planned[0]).toMatchObject({ id: 1, date: '2026-12-15' })
    expect(base.days[0].planned).toHaveLength(1)

    const copied = applyDropOptimistic(base, { session: source, sourceDate: '2026-12-14', targetDate: '2026-12-15', targetSession: null, mode: 'copy', conflicts: [] } as DropRequest)
    expect(copied.days[0].planned).toHaveLength(1)
    expect(copied.days[1].planned).toHaveLength(1)
    expect(copied.days[1].planned[0]).toMatchObject({ date: '2026-12-15', match: null })
    expect(copied.days[1].planned[0].id).toBeLessThan(0)
    expect(copied.totals.sessionsPlanned).toBe(3)
    expect(copied.totals.plannedDurationS).toBe(5400)

    const swapped = applyDropOptimistic(base, { session: source, sourceDate: '2026-12-14', targetDate: '2026-12-16', targetSession: target, mode: 'swap', conflicts: [] } as DropRequest)
    expect(swapped.days[0].planned[0].date).toBe('2026-12-16')
    expect(swapped.days[2].planned[0].date).toBe('2026-12-14')

    const payload = plannedCopyInput({ ...source, id: 1, match: target.match, garmin: { status: 'pushed', workoutId: 42, pushedAt: null, error: null }, feedbackStatus: 'done' }, '2026-12-18')
    expect(payload).toMatchObject({ date: '2026-12-18', title: 'Footing A', sport: 'run', source: 'manual' })
    expect(payload).not.toHaveProperty('id')
    expect(payload).not.toHaveProperty('match')
    expect(payload).not.toHaveProperty('garmin')
    expect(payload).not.toHaveProperty('feedbackStatus')
  })
})
