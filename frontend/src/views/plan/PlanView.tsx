import { CalendarDays, CalendarPlus, CalendarRange, ChevronDown, ChevronLeft, ChevronRight, Flag, Layers, Plus, Sparkles, Target, TriangleAlert } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { qk, useGoalMutations, useGoals, usePlanMutations, useProfile, useWeekPlan } from '../../api/queries'
import { useCalendarEvents, usePlanPhases } from '../../api/queriesV31'
import type { CalendarEvent, Goal, PlannedSession, WeekPlan } from '../../api/types'
import { CyclesTimeline } from '../../components/plan/CyclesTimeline'
import { EventDialog } from '../../components/plan/EventDialog'
import { GenerateDialog } from '../../components/plan/GenerateDialog'
import { GoalHorizon } from '../../components/plan/GoalHorizon'
import { datedGoals, horizonGoal, phaseAt } from '../../components/plan/longterm'
import { MonthCalendar } from '../../components/plan/MonthCalendar'
import { SessionDrawer } from '../../components/plan/SessionDrawer'
import { MenuItem, Popover } from '../../components/ui/Popover'
import { SegmentedControl } from '../../components/ui/SegmentedControl'
import { useStoredState } from '../../hooks/useStoredState'
import { GoalDialog } from '../../components/plan/GoalDialog'
import { GoalRow } from '../../components/plan/GoalRow'
import { PlanMark } from '../../components/ui/BrandIcon'
import { PlannedSessionDialog } from '../../components/plan/PlannedSessionDialog'
import { WeekBoard } from '../../components/plan/WeekBoard'
import { applyDropOptimistic, plannedCopyInput, type DropMode, type DropRequest } from '../../components/plan/weekDnd'
import { ratioPct, weekLabel } from '../../components/plan/planFormat'
import { Card } from '../../components/ui/Card'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { EmptyState, InlineError, PageHeader } from '../../components/ui/Misc'
import { PushTodayButton } from '../../components/plan/PushTodayButton'
import { Skeleton } from '../../components/ui/Skeleton'
import { useToast } from '../../components/ui/Toast'
import { useDocumentTitle } from '../../hooks/useDocumentTitle'
import { cn } from '../../lib/cn'
import { addDays, capitalize, fmtDateLong, fmtHM, fmtKm, fmtMonthYear, fmtNumber, mondayOf, parseLocal, todayISO } from '../../lib/format'
import { PLAN_SPORT_LABEL } from '../../lib/labels'
import { t } from '../../i18n'

type DayEntry = WeekPlan['days'][number]
type EventState = { date: string; event: CalendarEvent | null; adaptOnly?: boolean } | null

function emptyWeek(weekStart: string): DayEntry[] {
  return Array.from({ length: 7 }, (_, i) => ({ date: addDays(weekStart, i), planned: [], done: [] }))
}

function Progress({ label, done, planned, format }: { label: string; done: number; planned: number; format: (v: number) => string }) {
  const pct = ratioPct(done, planned)
  const width = pct === null ? (done > 0 ? 100 : 0) : Math.min(100, pct)
  const over = pct !== null && pct > 110
  return (
    <div className="min-w-0">
      <div className="flex items-baseline justify-between gap-2">
        <p className="text-xs font-medium text-ink-3">{label}</p>
        <p className="num text-xs text-ink-3">{pct === null ? (planned === 0 && done === 0 ? '—' : 'hors plan') : `${pct} %`}</p>
      </div>
      <p className="num mt-0.5 truncate text-lg font-semibold tracking-tight text-ink">
        {format(done)}
        <span className="text-sm font-medium text-ink-3"> / {planned > 0 ? format(planned) : '—'}</span>
      </p>
      <div
        className="mt-1.5 h-2 overflow-hidden rounded-full bg-track"
        role="progressbar"
        aria-label={t('plan.view.progressAria', { label, done: format(done), planned: planned > 0 ? format(planned) : t('plan.view.nothingPlanned') })}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(width)}
      >
        <div className={cn('h-full rounded-full transition-[width] duration-700', over ? 'bg-warn' : 'bg-accent')} style={{ width: `${width}%` }} />
      </div>
    </div>
  )
}

function WeekTotals({ week }: { week: WeekPlan | undefined }) {
  const tot = week?.totals
  if (!tot) {
    return (
      <div className="grid gap-4 sm:grid-cols-3">
        {[0, 1, 2].map((i) => (
          <Skeleton key={i} className="h-16" />
        ))}
      </div>
    )
  }
  return (
    <div className="grid gap-4 sm:grid-cols-3">
      <Progress label={t('plan.view.duration')} done={tot.doneDurationS} planned={tot.plannedDurationS} format={(v) => fmtHM(v)} />
      <Progress label={t('plan.view.distance')} done={tot.doneDistanceM} planned={tot.plannedDistanceM} format={(v) => fmtKm(v, 1)} />
      <Progress label={t('plan.view.sessions')} done={tot.sessionsDone} planned={tot.sessionsPlanned} format={(v) => String(v)} />
    </div>
  )
}

function GoalGroup({ title, goals, today, open: defaultOpen, children }: { title: string; goals: Goal[]; today: string; open?: boolean; children: (g: Goal) => ReactNode }) {
  if (goals.length === 0) return null
  return (
    <details className="group mt-4 border-t border-line pt-3" open={defaultOpen}>
      <summary className="flex min-h-10 list-none items-center justify-between gap-2 rounded-xl px-1 text-sm font-semibold text-ink-2 [&::-webkit-details-marker]:hidden">
        <span>
          {title} <span className="num text-ink-3">({goals.length})</span>
        </span>
        <ChevronDown className="size-4 text-ink-3 transition-transform group-open:rotate-180" aria-hidden="true" />
      </summary>
      <ul className="mt-2 space-y-2" data-today={today}>
        {goals.map(children)}
      </ul>
    </details>
  )
}

export default function PlanView() {
  useDocumentTitle(t('plan.view.title'))
  const profile = useProfile()
  const today = todayISO(profile.data?.timezone)
  const [anchor, setAnchor] = useState<string | null>(null)
  const weekStart = mondayOf(anchor ?? today)
  const currentWeek = mondayOf(today)
  const week = useWeekPlan(weekStart)
  const qc = useQueryClient()
  const goals = useGoals()
  const planMut = usePlanMutations()
  const goalMut = useGoalMutations()
  const { toast } = useToast()
  const [dropMode, setDropMode] = useState<DropMode>('move')

  const [sessionDialog, setSessionDialog] = useState<{ open: boolean; session: PlannedSession | null; date: string }>({ open: false, session: null, date: today })
  const [goalDialog, setGoalDialog] = useState<{ open: boolean; goal: Goal | null }>({ open: false, goal: null })
  const [deleteSession, setDeleteSession] = useState<PlannedSession | null>(null)
  const [deleteGoal, setDeleteGoal] = useState<Goal | null>(null)
  const [mode, setMode] = useStoredState<'cycles' | 'week' | 'month'>('stride.plan.view', 'week', (v) =>
    v === 'cycles' || v === 'month' || v === 'week' ? v : undefined,
  )
  const [genOpen, setGenOpen] = useState<{ horizon?: 'goal' } | null>(null)
  const [drawer, setDrawer] = useState<{ s: PlannedSession; edit: boolean } | null>(null)
  const [eventDlg, setEventDlg] = useState<EventState>(null)
  const [goalPick, setGoalPick] = useState<number | null>(null)
  const phases = usePlanPhases()
  const weekEvents = useCalendarEvents(weekStart, addDays(weekStart, 6), mode === 'week')
  const month = (anchor ?? today).slice(0, 7)
  const shiftMonth = (n: number) => {
    const p = parseLocal(`${month}-01`)
    if (!p) return
    const d = new Date(p.y, p.mo - 1 + n, 1)
    setAnchor(`${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-01`)
  }
  const monthTitle = (() => {
    const p = parseLocal(`${month}-01`)
    return p ? capitalize(fmtMonthYear(p.y, p.mo - 1)) : month
  })()

  const data = week.data && week.data.weekStart === weekStart ? week.data : undefined
  const days = data?.days ?? emptyWeek(weekStart)
  const stale = week.isFetching && !data

  const grouped = useMemo(() => {
    const list = goals.data ?? []
    const byDate = (a: Goal, b: Goal) => (a.targetDate ?? '9999').localeCompare(b.targetDate ?? '9999')
    return {
      active: list.filter((g) => g.status === 'active').sort(byDate),
      done: list.filter((g) => g.status === 'done').sort(byDate),
      archived: list.filter((g) => g.status === 'archived').sort(byDate),
    }
  }, [goals.data])

  const dated = useMemo(() => datedGoals(goals.data ?? [], today), [goals.data, today])
  const goal = dated.find((g) => g.id === goalPick) ?? horizonGoal(dated, phases.data ?? [])
  const goalsByDate = useMemo(() => new Map(dated.map((g) => [g.targetDate as string, g])), [dated])
  const weekPhase = phaseAt(phases.data ?? [], weekStart) ?? phaseAt(phases.data ?? [], addDays(weekStart, 6))
  const eventsOf = (date: string) => (weekEvents.data ?? []).filter((e) => e.startDate <= date && e.endDate >= date)

  const dragError = (e: unknown) => toast({ tone: 'error', title: t('plan.dnd.failed'), description: e instanceof Error ? e.message : undefined })

  const handleWeekDrop = async (drop: DropRequest) => {
    if (!data) return
    const snapshot = qc.getQueryData<WeekPlan>(qk.week(weekStart)) ?? data
    qc.setQueryData<WeekPlan>(qk.week(weekStart), (cur) => (cur ? applyDropOptimistic(cur, drop) : cur))
    const restore = () => qc.setQueryData(qk.week(weekStart), snapshot)
    const warning = drop.conflicts.length ? drop.conflicts.map((c) => t(`plan.dnd.conflicts.${c}`)).join(' · ') : undefined
    const tone = drop.conflicts.length ? 'info' : 'success'
    const undoTarget = (label: string, run: () => Promise<void>) => ({
      label,
      onClick: () => {
        void run().catch(dragError)
      },
    })
    try {
      if (drop.mode === 'move') {
        await planMut.update.mutateAsync({ id: drop.session.id, date: drop.targetDate })
        toast({
          title: t('plan.dnd.moved', { date: fmtDateLong(drop.targetDate) }),
          description: warning,
          tone,
          action: undoTarget(t('common.actions.undo'), async () => {
            await planMut.update.mutateAsync({ id: drop.session.id, date: drop.sourceDate })
          }),
        })
        return
      }
      if (drop.mode === 'copy') {
        const created = await planMut.create.mutateAsync(plannedCopyInput(drop.session, drop.targetDate))
        toast({
          title: t('plan.dnd.copied', { date: fmtDateLong(drop.targetDate) }),
          description: warning,
          tone,
          action: undoTarget(t('common.actions.undo'), async () => {
            await planMut.remove.mutateAsync(created.id)
          }),
        })
        return
      }
      if (drop.mode === 'swap' && drop.targetSession) {
        const target = drop.targetSession
        try {
          await planMut.update.mutateAsync({ id: drop.session.id, date: drop.targetDate })
          await planMut.update.mutateAsync({ id: target.id, date: drop.sourceDate })
        } catch (e) {
          await planMut.update.mutateAsync({ id: drop.session.id, date: drop.sourceDate }).catch(() => undefined)
          throw e
        }
        toast({
          title: t('plan.dnd.swapped'),
          description: [warning, `${drop.session.title} ↔ ${target.title}`].filter(Boolean).join(' · '),
          tone,
          action: undoTarget(t('common.actions.undo'), async () => {
            await planMut.update.mutateAsync({ id: drop.session.id, date: drop.sourceDate })
            await planMut.update.mutateAsync({ id: target.id, date: drop.targetDate })
          }),
        })
      }
    } catch (e) {
      restore()
      dragError(e)
    }
  }

  const addSession = (date: string) => setSessionDialog({ open: true, session: null, date })
  const editSession = (s: PlannedSession) => setDrawer({ s, edit: true })
  const openSession = (s: PlannedSession) => setDrawer({ s, edit: false })
  const defaultAddDate = weekStart === currentWeek ? today : weekStart
  const jump = (date: string) => {
    setAnchor(date)
    if (mode === 'week' && date > addDays(today, 56)) setMode('month')
  }

  const goalRow = (g: Goal) => (
    <GoalRow
      key={g.id}
      goal={g}
      today={today}
      onEdit={() => setGoalDialog({ open: true, goal: g })}
      onStatus={(status) =>
        goalMut.update.mutate(
          { id: g.id, status },
          { onSuccess: () => toast({ title: status === 'done' ? t('plan.view.goalDone') : status === 'archived' ? t('plan.view.goalArchived') : t('plan.view.goalReactivated'), description: g.title }) },
        )
      }
      onDelete={() => setDeleteGoal(g)}
    />
  )

  return (
    <div className="animate-in">
      <PageHeader
        title={t('plan.view.pageTitle')}
        subtitle={t('plan.view.pageSubtitle')}
        actions={
          <>
            <PushTodayButton date={today} />
            <Popover
              trigger={(p) => (
                <button type="button" className="btn btn-ghost" {...p}>
                  <Sparkles className="size-4 text-accent" aria-hidden="true" /> {t('plan.view.assistantPlanning')}
                </button>
              )}
            >
              {(close) => (
                <>
                  <MenuItem icon={<Sparkles className="text-accent" />} onSelect={() => { close(); setGenOpen({}) }}>
                    {t('plan.view.generate')}
                  </MenuItem>
                  <MenuItem icon={<TriangleAlert className="text-warn" />} onSelect={() => { close(); setEventDlg({ date: today, event: null }) }}>
                    {t('plan.view.event')}
                  </MenuItem>
                </>
              )}
            </Popover>
            <button type="button" className="btn btn-primary" onClick={() => addSession(defaultAddDate)}>
              <CalendarPlus className="size-4" aria-hidden="true" /> {t('plan.view.planSession')}
            </button>
          </>
        }
      />

      {goal && mode !== 'cycles' && (
        <GoalHorizon goals={dated} goal={goal} onGoal={setGoalPick} phases={phases.data ?? []} today={today} onJump={jump} onGenerate={() => setGenOpen({ horizon: 'goal' })} />
      )}

      {mode === 'cycles' ? (
        <div className="space-y-4">
          <div className="flex justify-end">
            <SegmentedControl
              ariaLabel={t('plan.view.display')}
              size="sm"
              value={mode}
              onChange={setMode}
              options={[
                { value: 'cycles', label: t('plan.view.cycles'), icon: <Layers /> },
                { value: 'week', label: t('plan.view.week'), icon: <CalendarRange /> },
                { value: 'month', label: t('plan.view.month'), icon: <CalendarDays /> },
              ]}
            />
          </div>
          <CyclesTimeline
            today={today}
            goals={goals.data ?? []}
            onJumpToWeek={(ws) => {
              setAnchor(ws)
              setMode('week')
            }}
          />
        </div>
      ) : (
        <Card
          as="section"
          aria-label={t('plan.view.weekShown')}
          title={<span className="num">{mode === 'month' ? monthTitle : weekLabel(weekStart)}</span>}
          subtitle={
            mode === 'month'
              ? t('plan.view.monthSubtitle')
              : `${weekStart === currentWeek ? t('plan.view.currentWeek') : weekStart < currentWeek ? t('plan.view.pastWeek') : t('plan.view.nextWeek')}${weekPhase ? ` · ${weekPhase.name}${weekPhase.weeklyVolumeKm ? t('plan.view.targetKm', { km: fmtNumber(weekPhase.weeklyVolumeKm) }) : ''}` : ''}`
          }
          icon={<PlanMark className="size-4" />}
          action={
            <div className="flex flex-wrap items-center gap-1.5">
              <SegmentedControl
                ariaLabel={t('plan.view.display')}
                size="sm"
                value={mode}
                onChange={setMode}
                options={[
                  { value: 'cycles', label: t('plan.view.cycles'), icon: <Layers /> },
                  { value: 'week', label: t('plan.view.week'), icon: <CalendarRange /> },
                  { value: 'month', label: t('plan.view.month'), icon: <CalendarDays /> },
                ]}
              />
              <button type="button" className="icon-btn size-9" onClick={() => (mode === 'month' ? shiftMonth(-1) : setAnchor(addDays(weekStart, -7)))} aria-label={mode === 'month' ? t('plan.view.prevMonth') : t('plan.view.prevWeek')}>
                <ChevronLeft className="size-4" />
              </button>
              <button type="button" className="btn btn-ghost h-9 min-h-9 px-3 text-xs max-sm:hidden" onClick={() => setAnchor(null)} disabled={mode === 'month' ? month === today.slice(0, 7) : weekStart === currentWeek}>
                {t('plan.view.today')}
              </button>
              <button type="button" className="icon-btn size-9" onClick={() => (mode === 'month' ? shiftMonth(1) : setAnchor(addDays(weekStart, 7)))} aria-label={mode === 'month' ? t('plan.view.nextMonth') : t('plan.view.nextWeekNav')}>
                <ChevronRight className="size-4" />
              </button>
              {goal && (
                <button type="button" className="icon-btn size-9" onClick={() => jump(goal.targetDate as string)} aria-label={t('plan.view.jumpGoal', { title: goal.title })} title={t('plan.view.jumpGoalShort')}>
                  <Flag className="size-4" />
                </button>
              )}
            </div>
          }
        >
          {mode === 'month' ? (
            <MonthCalendar
              month={month}
              today={today}
              onOpenSession={openSession}
              onOpenEvent={(e, date) => setEventDlg({ date, event: e })}
              goals={goalsByDate}
              phases={phases.data ?? []}
              onPickDay={(d) => {
                setAnchor(d)
                setMode('week')
              }}
            />
          ) : week.isError && !data ? (
            <InlineError>{week.error.message}</InlineError>
          ) : (
            <div aria-live="polite" aria-busy={week.isFetching}>
              <WeekTotals week={data} />
            </div>
          )}
        </Card>
      )}

      <div className={cn('mt-4 transition-opacity', stale && 'is-refetching', mode !== 'week' && 'hidden')} aria-busy={week.isFetching}>
        <div className="mb-3 flex flex-wrap items-center gap-2">
          <span className="text-xs font-medium text-ink-3">{t('plan.dnd.mode')}</span>
          <SegmentedControl<DropMode>
            ariaLabel={t('plan.dnd.mode')}
            size="sm"
            value={dropMode}
            onChange={setDropMode}
            options={[
              { value: 'move', label: t('plan.dnd.move') },
              { value: 'copy', label: t('plan.dnd.copy') },
              { value: 'swap', label: t('plan.dnd.swap') },
            ]}
          />
          <span className="hidden text-[11px] text-ink-3 sm:inline">{t('plan.dnd.hint')}</span>
        </div>
        <WeekBoard
          days={days}
          today={today}
          dropMode={dropMode}
          eventsOf={eventsOf}
          goalsByDate={goalsByDate}
          onAdd={addSession}
          onEdit={editSession}
          onDelete={setDeleteSession}
          onOpen={openSession}
          onEvent={setEventDlg}
          onDrop={(d) => void handleWeekDrop(d)}
        />
        {data && data.days.every((d) => d.planned.length === 0) && (
          <EmptyState
            className="mt-4"
            icon={<CalendarPlus />}
            title={t('plan.view.emptyWeek')}
            action={
              <button type="button" className="btn btn-primary" onClick={() => addSession(defaultAddDate)}>
                <Plus className="size-4" aria-hidden="true" /> {t('plan.view.planSession')}
              </button>
            }
          >
            {t('plan.view.emptyWeekHint')}
          </EmptyState>
        )}
      </div>

      <Card
        className="mt-6"
        title={t('plan.view.goals')}
        subtitle={t('plan.view.goalsSubtitle')}
        icon={<Target className="size-4" />}
        action={
          <button type="button" className="btn btn-ghost h-9 min-h-9 px-3 text-xs" onClick={() => setGoalDialog({ open: true, goal: null })}>
            <Plus className="size-4" aria-hidden="true" /> {t('common.actions.add')}
          </button>
        }
      >
        {goals.isPending ? (
          <div className="space-y-2">
            <Skeleton className="h-16" />
            <Skeleton className="h-16" />
          </div>
        ) : goals.isError ? (
          <InlineError>{goals.error.message}</InlineError>
        ) : (goals.data ?? []).length === 0 ? (
          <EmptyState
            icon={<Target />}
            title={t('plan.view.noGoal')}
            action={
              <button type="button" className="btn btn-primary" onClick={() => setGoalDialog({ open: true, goal: null })}>
                <Plus className="size-4" aria-hidden="true" /> {t('plan.view.defineGoal')}
              </button>
            }
          >
            {t('plan.view.noGoalHint')}
          </EmptyState>
        ) : (
          <>
            {grouped.active.length > 0 ? (
              <ul className="space-y-2">{grouped.active.map(goalRow)}</ul>
            ) : (
              <p className="text-sm text-ink-3">{t('plan.view.noActiveGoal')}</p>
            )}
            <GoalGroup title={t('plan.view.reached')} goals={grouped.done} today={today}>
              {goalRow}
            </GoalGroup>
            <GoalGroup title={t('plan.view.archived')} goals={grouped.archived} today={today}>
              {goalRow}
            </GoalGroup>
          </>
        )}
      </Card>

      <PlannedSessionDialog
        open={sessionDialog.open}
        session={sessionDialog.session}
        defaultDate={sessionDialog.date}
        onClose={() => setSessionDialog((s) => ({ ...s, open: false }))}
      />
      {genOpen && <GenerateDialog open onClose={() => setGenOpen(null)} today={today} goals={dated} initialHorizon={genOpen.horizon} initialGoalId={goal?.id} />}
      <SessionDrawer session={drawer?.s ?? null} startInEdit={drawer?.edit} onClose={() => setDrawer(null)} />
      {eventDlg && <EventDialog open onClose={() => setEventDlg(null)} today={today} date={eventDlg.date} event={eventDlg.event} adaptOnly={eventDlg.adaptOnly} />}
      <GoalDialog open={goalDialog.open} goal={goalDialog.goal} onClose={() => setGoalDialog((s) => ({ ...s, open: false }))} />
      <ConfirmDialog
        open={deleteSession !== null}
        onClose={() => setDeleteSession(null)}
        title={t('plan.view.deleteSession')}
        message={
          deleteSession && (
            <p>
              {t('plan.view.deleteSessionBody', { title: deleteSession.title, sport: PLAN_SPORT_LABEL[deleteSession.sport].toLowerCase(), date: fmtDateLong(deleteSession.date) })}
            </p>
          )
        }
        confirmLabel={t('common.actions.delete')}
        danger
        busy={planMut.remove.isPending}
        onConfirm={() =>
          deleteSession &&
          planMut.remove.mutate(deleteSession.id, {
            onSuccess: () => {
              toast({ title: t('plan.view.sessionDeleted') })
              setDeleteSession(null)
            },
            onError: (e) => toast({ tone: 'error', title: t('plan.view.deleteFailed'), description: e.message }),
          })
        }
      />
      <ConfirmDialog
        open={deleteGoal !== null}
        onClose={() => setDeleteGoal(null)}
        title={t('plan.view.deleteGoal')}
        message={deleteGoal && <p>{t('plan.view.deleteGoalBody', { title: deleteGoal.title })}</p>}
        confirmLabel={t('common.actions.delete')}
        danger
        busy={goalMut.remove.isPending}
        onConfirm={() =>
          deleteGoal &&
          goalMut.remove.mutate(deleteGoal.id, {
            onSuccess: () => {
              toast({ title: t('plan.view.goalDeleted') })
              setDeleteGoal(null)
            },
            onError: (e) => toast({ tone: 'error', title: t('plan.view.deleteFailed'), description: e.message }),
          })
        }
      />
    </div>
  )
}
