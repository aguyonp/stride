import type { ActivitySummary, MatchStatus } from '../../api/types'
import { cn } from '../../lib/cn'
import { fmtDuration, fmtKm, fmtPace } from '../../lib/format'
import { KudosBadge } from '../dashboard/RecordsCard'
import { ActivityIcon } from '../ui/icons'
import { MatchBadge } from './MatchBadge'

/** Activity done that day; `extra` flags it « Hors plan » (no matching planned session). */
export function DoneActivityRow({ activity: a, extra = true, className }: { activity: ActivitySummary; extra?: boolean; className?: string }) {
  return (
    <div className={cn('min-w-0 rounded-2xl border border-line px-3 py-2.5', className)}>
      <div className="flex min-w-0 items-start gap-2.5">
        <span className="grid size-8 flex-none place-items-center rounded-xl bg-track text-ink-2">
          <ActivityIcon sport={a.sport} type={a.type} className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          <p className="flex min-w-0 items-center gap-1.5 text-sm font-semibold text-ink" title={a.name}>
            <span className="truncate">{a.name}</span>
            <KudosBadge count={a.kudos} className="flex-none" />
          </p>
          <p className="num truncate text-xs text-ink-3">
            {a.distanceM ? `${fmtKm(a.distanceM, 1)} · ` : ''}
            {fmtDuration(a.durationS)}
            {a.isRunning && a.avgPaceSecPerKm ? ` · ${fmtPace(a.avgPaceSecPerKm)}` : ''}
          </p>
        </div>
      </div>
      {(extra || a.feedbackStatus) && (
        <div className="mt-2 flex flex-wrap gap-1.5">
          {extra && <MatchBadge status="extra" />}
          {a.feedbackStatus && (['done', 'partial', 'missed', 'extra'] as string[]).includes(a.feedbackStatus) && <MatchBadge status={a.feedbackStatus as MatchStatus} />}
        </div>
      )}
    </div>
  )
}
