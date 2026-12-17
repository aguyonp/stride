import type { PlannedSession, PlannedSessionInput, WeekPlan } from '../../api/types'

export type DropMode = 'move' | 'copy' | 'swap'

export type ConflictCode = 'sameDay' | 'past' | 'event' | 'done' | 'crowded' | 'noSwapTarget'

export interface DropRequest {
  session: PlannedSession
  sourceDate: string
  targetDate: string
  targetSession: PlannedSession | null
  mode: DropMode
  conflicts: ConflictCode[]
}

export interface ConflictInput {
  mode: DropMode
  session: PlannedSession
  sourceDate: string
  targetDate: string
  targetSession: PlannedSession | null
  targetHasEvent: boolean
  sourceHasEvent?: boolean
  targetPlannedCount: number
  today: string
}

/** Build the create payload when a planned session is dropped in copy mode. */
export function plannedCopyInput(s: PlannedSession, date: string): PlannedSessionInput {
  return {
    date,
    sport: s.sport,
    title: s.title,
    targetDurationS: s.targetDurationS,
    targetDistanceM: s.targetDistanceM,
    targetPaceMinSecPerKm: s.targetPaceMinSecPerKm,
    targetPaceMaxSecPerKm: s.targetPaceMaxSecPerKm,
    targetCadenceSpm: s.targetCadenceSpm,
    instructions: s.instructions,
    steps: s.steps,
    source: 'manual',
  }
}

const isDone = (s: PlannedSession | null | undefined) => s?.match?.status === 'done' || s?.match?.status === 'partial'

/** Warnings and invalid drops for a week drag-and-drop operation. */
export function conflictsFor(c: ConflictInput): ConflictCode[] {
  const out: ConflictCode[] = []
  const same = c.sourceDate === c.targetDate
  if (same && (c.mode === 'move' || c.mode === 'swap')) out.push('sameDay')
  if (c.mode === 'swap' && (!c.targetSession || c.targetSession.id === c.session.id)) out.push('noSwapTarget')
  if (same || out.includes('noSwapTarget')) return out
  if (c.targetDate < c.today) out.push('past')
  if (c.targetHasEvent || (c.mode === 'swap' && c.sourceHasEvent)) out.push('event')
  if (isDone(c.session) || (c.mode === 'swap' && isDone(c.targetSession))) out.push('done')
  if (c.mode !== 'swap' && c.targetPlannedCount > 0) out.push('crowded')
  return out
}

/** Optimistic week update shown immediately while the API request is in flight. */
export function applyDropOptimistic(week: WeekPlan, d: DropRequest): WeekPlan {
  const days = week.days.map((day) => ({ ...day, planned: [...day.planned], done: [...day.done] }))
  const source = days.find((x) => x.date === d.sourceDate)
  const target = days.find((x) => x.date === d.targetDate)
  if (!source || !target) return week
  if (d.mode === 'move') {
    source.planned = source.planned.filter((p) => p.id !== d.session.id)
    target.planned = [...target.planned, { ...d.session, date: d.targetDate }]
    return { ...week, days }
  }
  if (d.mode === 'copy') {
    const copy: PlannedSession = { ...d.session, id: -Math.max(1, Date.now() % 1_000_000_000), date: d.targetDate, match: null }
    target.planned = [...target.planned, copy]
    return {
      ...week,
      days,
      totals: {
        ...week.totals,
        plannedDurationS: week.totals.plannedDurationS + (d.session.targetDurationS ?? 0),
        plannedDistanceM: week.totals.plannedDistanceM + (d.session.targetDistanceM ?? 0),
        sessionsPlanned: week.totals.sessionsPlanned + (d.session.sport === 'rest' ? 0 : 1),
      },
    }
  }
  if (!d.targetSession) return week
  source.planned = source.planned.map((p) => (p.id === d.session.id ? { ...p, date: d.targetDate } : p))
  target.planned = target.planned.map((p) => (p.id === d.targetSession!.id ? { ...p, date: d.sourceDate } : p))
  return { ...week, days }
}
