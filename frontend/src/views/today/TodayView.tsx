import { ArrowRight, CheckCircle2, History, Pencil, Sparkles } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Link } from 'wouter'
import { useActivities, useDayRehab, useDayView, useProfile } from '../../api/queries'
import { useStandalone } from '../../api/queriesV31'
import type { DayView, Me, PlannedSession, RehabStatus } from '../../api/types'
import { SessionAdaptStrip } from '../../components/plan/morph/MorphActions'
import { DirectiveBadge } from '../../components/share/ShareMarkers'
import { TodayCard } from '../../components/dashboard/TodayCard'
import { Card } from '../../components/ui/Card'
import { InlineError } from '../../components/ui/Misc'
import { Skeleton } from '../../components/ui/Skeleton'
import { ReadinessBanner } from '../../components/v3/ReadinessBanner'
import { useDocumentTitle } from '../../hooks/useDocumentTitle'
import { capitalize, fmtDateLong, fmtDateShort, todayISO } from '../../lib/format'
import { ui } from '../../state/ui'
import { ErrorView } from '../StateViews'
import { t } from '../../i18n'

type NextAction =
  | { kind: 'checkin' | 'session' | 'feeling' | 'feeling-plan' | 'done'; title: string; body: string; action: string; href?: string; activityId?: number; planned?: PlannedSession }

function deriveNextAction(day: DayView, rehab: RehabStatus | undefined, today: string): NextAction {
  if (!day.checkin) {
    return { kind: 'checkin', title: t('dashboard.today.nextCheckinTitle'), body: t('dashboard.today.nextCheckinBody'), action: t('dashboard.today.nextCheckinAction') }
  }
  const upcoming = [
    ...day.planned.filter((p) => !p.match || p.match.status === 'upcoming'),
    ...day.upcoming.filter((p) => p.date > today),
  ].sort((a, b) => a.date.localeCompare(b.date))[0]
  if (upcoming) {
    return {
      kind: 'session',
      title: t('dashboard.today.nextSessionTitle'),
      body: upcoming.date === today ? t('dashboard.today.nextSessionToday', { title: upcoming.title }) : t('dashboard.today.nextSessionLater', { date: fmtDateShort(upcoming.date), title: upcoming.title }),
      action: t('dashboard.today.nextSessionAction'),
      href: '/plan',
    }
  }
  const missed = day.planned.find((p) => p.match?.status === 'missed' && !p.feedbackStatus)
  if (missed) {
    return { kind: 'feeling-plan', title: t('dashboard.today.nextFeelingTitle'), body: t('dashboard.today.nextFeelingBody', { title: missed.title }), action: t('dashboard.today.nextFeelingAction'), planned: missed }
  }
  const done = day.activities[0]
  if (done) {
    const session = rehab?.recentSessions.find((s) => s.activity.id === done.id)
    const hasFeedback = session ? !!session.notes.feedbackStatus || session.notes.painDuring != null || !!session.notes.note : done.hasNotes
    if (!hasFeedback) {
      return { kind: 'feeling', title: t('dashboard.today.nextFeelingTitle'), body: t('dashboard.today.nextFeelingBody', { title: done.name }), action: t('dashboard.today.nextFeelingAction'), activityId: done.id }
    }
  }
  return { kind: 'done', title: t('dashboard.today.nextDoneTitle'), body: t('dashboard.today.nextDoneBody'), action: t('dashboard.today.nextDoneAction'), href: '/sessions' }
}

function NextActionCard({ day, rehab, onCheckin }: { day: DayView | null; rehab: RehabStatus | undefined; onCheckin: () => void }) {
  if (!day) {
    return (
      <Card title={t('dashboard.today.nextAction')} icon={<Sparkles className="size-4" />}>
        <Skeleton className="h-24" />
      </Card>
    )
  }
  const next = deriveNextAction(day, rehab, day.date)
  const icon = next.kind === 'done' ? <CheckCircle2 className="size-4 text-ok" aria-hidden="true" /> : next.kind === 'feeling' || next.kind === 'feeling-plan' ? <Pencil className="size-4" aria-hidden="true" /> : <Sparkles className="size-4" aria-hidden="true" />
  return (
    <Card title={t('dashboard.today.nextAction')} icon={<Sparkles className="size-4" />} aria-label={t('dashboard.today.nextAction')}>
      <div className="flex items-start gap-2.5">
        <span className="mt-0.5 grid size-8 flex-none place-items-center rounded-xl bg-accent/12 text-accent [&>svg]:size-4">{icon}</span>
        <div className="min-w-0">
          <p className="text-sm font-semibold text-ink">{next.title}</p>
          <p className="mt-0.5 text-xs text-ink-2">{next.body}</p>
        </div>
      </div>
      <div className="mt-3">
        {next.kind === 'checkin' ? (
          <button type="button" className="btn btn-primary min-h-9 px-3 text-xs" onClick={onCheckin}>
            {next.action} <ArrowRight className="size-3.5" aria-hidden="true" />
          </button>
        ) : next.kind === 'feeling' ? (
          <button
            type="button"
            className="btn btn-primary min-h-9 px-3 text-xs"
            onClick={() => {
              ui.selectActivity(next.activityId ?? null)
              ui.openFeeling()
            }}
          >
            {next.action} <ArrowRight className="size-3.5" aria-hidden="true" />
          </button>
        ) : next.kind === 'feeling-plan' && next.planned ? (
          <button
            type="button"
            className="btn btn-primary min-h-9 px-3 text-xs"
            onClick={() =>
              ui.openFeelingForPlan({
                plannedId: next.planned!.id,
                title: next.planned!.title,
                date: next.planned!.date,
                feedbackStatus: next.planned!.feedbackStatus,
                feedbackNote: next.planned!.feedbackNote,
                feedbackPainDuring: next.planned!.feedbackPainDuring,
                feedbackPainCold: next.planned!.feedbackPainCold,
                feedbackPainNextMorning: next.planned!.feedbackPainNextMorning,
              })
            }
          >
            {next.action} <ArrowRight className="size-3.5" aria-hidden="true" />
          </button>
        ) : (
          <Link href={next.href ?? '/sessions'} className="btn btn-ghost min-h-9 px-3 text-xs">
            {next.action} <ArrowRight className="size-3.5" aria-hidden="true" />
          </Link>
        )}
      </div>
    </Card>
  )
}

function RecentSessionsCard() {
  const list = useActivities({})
  const items = useMemo(() => list.data?.pages.flatMap((p) => p.items).slice(0, 3) ?? [], [list.data])
  return (
    <Card title={t('dashboard.today.recentSessions')} icon={<History className="size-4" />}>
      {list.isError ? (
        <InlineError>{list.error.message}</InlineError>
      ) : list.isPending ? (
        <Skeleton className="h-24" />
      ) : items.length === 0 ? (
        <p className="text-xs text-ink-3">{t('dashboard.today.noRecentSessions')}</p>
      ) : (
        <ul className="space-y-1.5">
          {items.map((a) => (
            <li key={a.id}>
              <Link href={`/activities/${a.id}`} className="flex items-center justify-between gap-2 rounded-lg px-1.5 py-1.5 text-xs transition-colors hover:bg-track/60">
                <span className="min-w-0 truncate font-medium text-ink">{a.name}</span>
                <span className="num flex-none text-ink-3">{fmtDateShort(a.date)}</span>
              </Link>
            </li>
          ))}
        </ul>
      )}
      <Link href="/sessions" className="mt-2 inline-flex items-center gap-1 text-xs font-medium text-accent hover:underline">
        {t('dashboard.today.allSessions')} <ArrowRight className="size-3" aria-hidden="true" />
      </Link>
    </Card>
  )
}

/** Daily cockpit (page d'accueil): readiness, today's session, rehab summary, check-in, alerts and next action. */
export function TodayView({ me }: { me: Me }) {
  const profile = useProfile()
  const today = todayISO(profile.data?.timezone)
  const day = useDayView(today)
  const rehab = useDayRehab(today)
  const standalone = useStandalone()
  const [checkinRequest, setCheckinRequest] = useState(0)
  useDocumentTitle(t('dashboard.today.title'))

  useEffect(() => {
    ui.selectActivity(null)
    return () => ui.selectActivity(null)
  }, [])

  const openCheckin = () => {
    setCheckinRequest((n) => n + 1)
    requestAnimationFrame(() => document.getElementById('today-checkin')?.scrollIntoView({ behavior: 'smooth', block: 'center' }))
  }
  const openFeeling = () => {
    ui.selectActivity(day.data?.activities[0]?.id ?? null)
    ui.openFeeling()
  }
  const d = day.data && day.data.date === today ? day.data : null

  if (day.isError && !d) {
    return <ErrorView error={day.error} onRetry={() => void day.refetch()} />
  }

  return (
    <div className="space-y-4 lg:space-y-5">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <p className="label-caps">{capitalize(fmtDateLong(today))}</p>
          <h1 className="mt-1 text-2xl font-semibold tracking-tight text-ink">{t('dashboard.today.greeting', { name: me.displayName })}</h1>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button type="button" className="btn btn-primary h-10 min-h-10 px-3 text-sm" onClick={openCheckin}>
            <Pencil className="size-4" aria-hidden="true" /> {d?.checkin ? t('dashboard.today.edit') : t('dashboard.today.checkin')}
          </button>
          <button type="button" className="btn btn-ghost h-10 min-h-10 px-3 text-sm" onClick={openFeeling}>
            {t('dashboard.today.quickFeeling')}
          </button>
          <Link href="/sessions" className="btn btn-ghost h-10 min-h-10 px-3 text-sm">
            <History className="size-4" aria-hidden="true" /> {t('dashboard.today.allSessions')}
          </Link>
        </div>
      </header>

      {d?.readiness && !(standalone && d.readiness.level === 'unknown') && <ReadinessBanner r={d.readiness} brief />}
      <div className="space-y-2 empty:hidden">
        <DirectiveBadge today={today} />
        <SessionAdaptStrip today={today} />
      </div>

      <div className="grid gap-4 lg:grid-cols-12 lg:grid-rows-[auto_1fr] lg:gap-x-6 lg:gap-y-5">
        <div className="order-2 min-w-0 lg:col-span-8 lg:col-start-1 lg:row-span-2 lg:row-start-1">
          <TodayCard date={today} showReadiness={false} checkinRequest={checkinRequest} />
        </div>
        <aside className="contents lg:col-span-4 lg:col-start-9 lg:row-span-2 lg:row-start-1 lg:flex lg:flex-col lg:gap-4" aria-label={t('dashboard.today.aside')}>
          <div className="order-1 min-w-0">
            <NextActionCard day={d} rehab={rehab.data} onCheckin={openCheckin} />
          </div>
          <div className="order-3 min-w-0">
            <RecentSessionsCard />
          </div>
        </aside>
      </div>
    </div>
  )
}
