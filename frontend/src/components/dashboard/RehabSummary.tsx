import { HeartPulse } from 'lucide-react'
import type { BodyStressEntry, MatchStatus, RehabStatus } from '../../api/types'
import { cn } from '../../lib/cn'
import { fmtClock, fmtNumber, isNum } from '../../lib/format'
import { BODY_SIDE_LABEL, BODY_ZONE_META } from '../bodymap/bodyMapMeta'
import { Badge } from '../ui/Badge'
import { MatchBadge } from '../plan/MatchBadge'
import { t } from '../../i18n'

const SESSION_STATUSES: MatchStatus[] = ['done', 'partial', 'missed', 'extra']
const HIDDEN_LOAD_KEYS = ['unrecorded_bike', 'manual_work', 'squatting', 'prolonged_sitting', 'heavy_walking', 'other'] as const

export interface SessionFeedback {
  title: string
  status: MatchStatus | null
  painDuring: number | null
  painCold: number | null
  note: string
}

const asSessionStatus = (raw: string | null | undefined): MatchStatus | null =>
  raw && (SESSION_STATUSES as string[]).includes(raw) ? (raw as MatchStatus) : null

const hiddenLoadLabel = (key: string) => ((HIDDEN_LOAD_KEYS as readonly string[]).includes(key) ? t(`dashboard.rehab.hiddenLoads.${key as (typeof HIDDEN_LOAD_KEYS)[number]}`) : key)

const momentLabel = (moment: string): string => {
  if (moment === 'morning') return t('dashboard.rehab.moment.morning')
  if (moment === 'evening') return t('dashboard.rehab.moment.evening')
  const clock = fmtClock(moment)
  return clock === '—' ? moment : clock
}

/** Pick today's session feedback from the activity notes or the planned-session feedback. */
export function pickSessionFeedback(status: RehabStatus): SessionFeedback | null {
  const sessions = (status.recentSessions ?? []).filter((s) => s.activity.date === status.date)
  for (const s of sessions) {
    const planned = (status.todayPlanned ?? []).find((p) => p.match?.activityId === s.activity.id)
    const st = asSessionStatus(s.notes.feedbackStatus) ?? asSessionStatus(planned?.feedbackStatus) ?? asSessionStatus(planned?.match?.status) ?? asSessionStatus(s.activity.planStatus)
    const pain = isNum(s.notes.painDuring) ? s.notes.painDuring : isNum(s.activity.painDuring) ? s.activity.painDuring : null
    const painCold = isNum(s.notes.painCold) ? s.notes.painCold : null
    const note = s.notes.note || planned?.feedbackNote || ''
    if (st || isNum(pain) || isNum(painCold) || note) {
      return { title: planned?.title || s.activity.name || t('plan.card.session'), status: st, painDuring: pain, painCold, note }
    }
  }
  for (const p of status.todayPlanned ?? []) {
    const st = asSessionStatus(p.feedbackStatus) ?? asSessionStatus(p.match?.status)
    const linked = p.match?.activityId ? (status.recentSessions ?? []).find((s) => s.activity.id === p.match?.activityId) : undefined
    const pain = linked ? (isNum(linked.notes.painDuring) ? linked.notes.painDuring : isNum(linked.activity.painDuring) ? linked.activity.painDuring : null) : isNum(p.feedbackPainDuring) ? p.feedbackPainDuring : null
    const painCold = linked ? (isNum(linked.notes.painCold) ? linked.notes.painCold : null) : isNum(p.feedbackPainCold) ? p.feedbackPainCold : null
    const note = p.feedbackNote || linked?.notes.note || ''
    if (p.feedbackStatus || ['done', 'partial', 'missed', 'extra'].includes(p.match?.status ?? '') || note || isNum(pain) || isNum(painCold)) {
      return { title: p.title || t('plan.card.session'), status: st, painDuring: pain, painCold, note }
    }
  }
  return null
}

const pickPain = (status: RehabStatus): BodyStressEntry | null => {
  const today = (status.recentPain ?? []).filter((e) => e.date === status.date)
  if (today.length === 0) return null
  return [...today].sort((a, b) => b.painScore - a.painScore || (b.updatedAt ?? '').localeCompare(a.updatedAt ?? ''))[0]
}

export function hasRehabContent(status: RehabStatus): boolean {
  const c = status.checkin
  const structured =
    !!c && (!!c.moment || isNum(c.fatigue) || isNum(c.sleepQuality) || (Array.isArray(c.hiddenLoad) && c.hiddenLoad.length > 0))
  return status.health?.focusArea !== 'none' || structured || pickPain(status) !== null || pickSessionFeedback(status) !== null
}

/** Compact daily rehab summary: structured check-in, tracked pain and today's session feedback. */
export function RehabSummary({ status, className }: { status: RehabStatus | null; className?: string }) {
  if (!status || !hasRehabContent(status)) return null
  const c = status.checkin
  const moment = c?.moment ? momentLabel(c.moment) : null
  const hidden = (c?.hiddenLoad ?? []).filter(Boolean)
  const hasCheckinValues = !!c && (isNum(c.fatigue) || isNum(c.sleepQuality) || hidden.length > 0)
  const pain = pickPain(status)
  const feedback = pickSessionFeedback(status)
  const painTone = pain ? (pain.painScore >= 7 ? 'danger' : pain.painScore >= 4 ? 'warn' : 'ok') : null
  return (
    <section aria-label={t('dashboard.rehab.title')} className={cn('glass-inset rounded-xl px-3 py-2.5', className)}>
      <p className="flex items-center gap-1.5 text-[11px] font-medium tracking-wide text-ink-3 uppercase">
        <HeartPulse className="size-3.5 text-accent" aria-hidden="true" /> {t('dashboard.rehab.title')}
      </p>
      <div className="mt-2 grid gap-2.5 sm:grid-cols-3">
        <div className="min-w-0">
          <p className="text-[11px] text-ink-3">
            {t('dashboard.rehab.checkin')}
            {moment ? ` · ${moment}` : ''}
          </p>
          {hasCheckinValues ? (
            <>
              {(isNum(c?.fatigue) || isNum(c?.sleepQuality)) && (
                <p className="num mt-0.5 flex flex-wrap gap-x-3 gap-y-0.5 text-xs text-ink-2">
                  {isNum(c?.fatigue) && (
                    <span>
                      {t('dashboard.rehab.fatigue')} <strong className="text-ink">{fmtNumber(c.fatigue)}</strong>/10
                    </span>
                  )}
                  {isNum(c?.sleepQuality) && (
                    <span>
                      {t('dashboard.rehab.sleepQuality')} <strong className="text-ink">{fmtNumber(c.sleepQuality)}</strong>/10
                    </span>
                  )}
                </p>
              )}
              {hidden.length > 0 && (
                <div className="mt-1 flex min-w-0 flex-wrap gap-1">
                  {hidden.map((key) => (
                    <span key={key} className="rounded-full border border-line bg-track/60 px-1.5 py-0.5 text-[10px] text-ink-2">
                      {hiddenLoadLabel(key)}
                    </span>
                  ))}
                </div>
              )}
            </>
          ) : (
            <p className="mt-0.5 text-xs text-ink-3">{t('dashboard.rehab.noCheckin')}</p>
          )}
        </div>

        <div className="min-w-0">
          <p className="text-[11px] text-ink-3">{t('dashboard.rehab.pain')}</p>
          {pain ? (
            <div className="mt-0.5 flex min-w-0 flex-wrap items-center gap-1.5 text-xs">
              <span className="min-w-0 font-medium text-ink">
                {BODY_ZONE_META[pain.zone]?.label ?? pain.zoneLabel}
                {pain.side ? ` · ${BODY_SIDE_LABEL[pain.side]}` : ''}
              </span>
              <Badge level={painTone ?? 'info'}>{t('dashboard.rehab.painScale', { value: fmtNumber(pain.painScore) })}</Badge>
            </div>
          ) : (
            <p className="mt-0.5 text-xs text-ink-3">{t('dashboard.rehab.noPain')}</p>
          )}
        </div>

        <div className="min-w-0">
          <p className="text-[11px] text-ink-3">{t('dashboard.rehab.session')}</p>
          {feedback ? (
            <>
              <div className="mt-0.5 flex min-w-0 flex-wrap items-center gap-1.5">
                <span className="min-w-0 text-xs font-medium break-words text-ink" title={feedback.title}>
                  {feedback.title}
                </span>
                {feedback.status && <MatchBadge status={feedback.status} />}
              </div>
              {isNum(feedback.painDuring) && (
                <p className="num mt-0.5 text-[11px] text-ink-2">{t('dashboard.rehab.painDuring', { value: fmtNumber(feedback.painDuring, 1, { trim: true }) })}</p>
              )}
              {isNum(feedback.painCold) && (
                <p className="num mt-0.5 text-[11px] text-ink-2">{t('dashboard.rehab.painCold', { value: fmtNumber(feedback.painCold, 1, { trim: true }) })}</p>
              )}
              {feedback.note && <p className="mt-0.5 truncate text-[11px] text-ink-3">{t('common.ui.quoted', { text: feedback.note })}</p>}
            </>
          ) : (
            <p className="mt-0.5 text-xs text-ink-3">{t('dashboard.rehab.noSession')}</p>
          )}
        </div>
      </div>
    </section>
  )
}
