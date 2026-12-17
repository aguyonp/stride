import { Flag, GripVertical, MoreHorizontal, Plus, TriangleAlert, Wand2 } from 'lucide-react'
import { useEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent } from 'react'
import { createPortal } from 'react-dom'
import type { ActivitySummary, CalendarEvent, Goal, PlannedSession, WeekPlan } from '../../api/types'
import { cn } from '../../lib/cn'
import { capitalize, fmtDateLong, fmtWeekdayShort, parseLocal } from '../../lib/format'
import { DoneActivityRow } from './DoneActivityRow'
import { EventChip } from './EventDialog'
import { MorphTrigger } from './morph/MorphActions'
import { isMorphCandidate } from './morph/morphFormat'
import { PlannedSessionCard } from './PlannedSessionCard'
import { conflictsFor, type ConflictCode, type DropMode, type DropRequest } from './weekDnd'
import { MenuItem, Popover } from '../ui/Popover'
import { useToast } from '../ui/Toast'
import { t } from '../../i18n'

type DayEntry = WeekPlan['days'][number]
type EventState = { date: string; event: CalendarEvent | null; adaptOnly?: boolean } | null

export interface WeekBoardProps {
  days: DayEntry[]
  today: string
  dropMode: DropMode
  eventsOf: (date: string) => CalendarEvent[]
  goalsByDate: Map<string, Goal>
  onAdd: (date: string) => void
  onEdit: (s: PlannedSession) => void
  onDelete: (s: PlannedSession) => void
  onOpen: (s: PlannedSession) => void
  onEvent: (e: EventState) => void
  onDrop: (drop: DropRequest) => void
}

interface DragState {
  session: PlannedSession
  sourceDate: string
  mode: DropMode
  x: number
  y: number
  overDate: string | null
  overSessionId: number | null
  conflicts: ConflictCode[]
  keyboard: boolean
}

interface Pending {
  session: PlannedSession
  sourceDate: string
  pointerId: number
  startX: number
  startY: number
  lastX: number
  lastY: number
  touch: boolean
  timer: number | null
}

interface DragHandleProps {
  session: PlannedSession
  sourceDate: string
  dragging: boolean
}

interface DayProps {
  day: DayEntry
  today: string
  layout: 'column' | 'row'
  events: CalendarEvent[]
  goal: Goal | null
  onAdd: (date: string) => void
  onEdit: (s: PlannedSession) => void
  onDelete: (s: PlannedSession) => void
  onOpen: (s: PlannedSession) => void
  onEvent: (e: EventState) => void
  dragging: boolean
  dragSessionId: number | null
  overDate: string | null
  overSessionId: number | null
  onPointerDown: (e: ReactPointerEvent<HTMLButtonElement>, session: PlannedSession, sourceDate: string) => void
  onHandleKeyDown: (e: ReactKeyboardEvent<HTMLButtonElement>, session: PlannedSession, sourceDate: string) => void
}

function DragHandle({ session, sourceDate, dragging, onPointerDown, onHandleKeyDown }: DragHandleProps & Pick<DayProps, 'onPointerDown' | 'onHandleKeyDown'>) {
  return (
    <button
      type="button"
      className={cn('icon-btn size-7 flex-none cursor-grab touch-none active:cursor-grabbing', dragging && 'text-accent')}
      aria-label={t('plan.dnd.handle', { title: session.title })}
      onPointerDown={(e) => onPointerDown(e, session, sourceDate)}
      onKeyDown={(e) => onHandleKeyDown(e, session, sourceDate)}
    >
      <GripVertical className="size-4" aria-hidden="true" />
    </button>
  )
}

function DayBlock({
  day,
  today,
  layout,
  events,
  goal,
  onAdd,
  onEdit,
  onDelete,
  onOpen,
  onEvent,
  dragging,
  dragSessionId,
  overDate,
  overSessionId,
  onPointerDown,
  onHandleKeyDown,
}: DayProps) {
  const isToday = day.date === today
  const past = day.date < today
  const matchedIds = new Set(day.planned.map((p) => p.match?.activityId).filter((id): id is number => id !== null && id !== undefined))
  const extras = day.done.filter((a) => !matchedIds.has(a.id))
  const byId = new Map<number, ActivitySummary>(day.done.map((a) => [a.id, a]))
  const p = parseLocal(day.date)
  const longLabel = capitalize(fmtDateLong(day.date))
  const empty = day.planned.length === 0 && extras.length === 0
  const compact = layout === 'column'
  const isOver = dragging && overDate === day.date
  return (
    <section
      data-week-day={day.date}
      aria-label={`${longLabel}${isToday ? t('plan.view.todaySuffix') : ''}`}
      className={cn(
        'relative min-w-0 rounded-2xl border border-line bg-white/[0.02] p-3 transition-shadow',
        isToday && 'border-accent/50 ring-1 ring-accent/40',
        past && !isToday && 'opacity-90',
        layout === 'row' && 'sm:p-4',
        dragging && 'border-dashed border-accent/50',
        isOver && 'border-accent bg-accent/[0.04] ring-2 ring-accent/60',
      )}
    >
      {isOver && (
        <span className="pointer-events-none absolute -top-2.5 left-1/2 z-10 -translate-x-1/2 rounded-full bg-accent px-2 py-0.5 text-[10px] font-semibold text-on-accent shadow">
          {t('plan.dnd.dropHere')}
        </span>
      )}
      <header className="mb-2.5 flex flex-wrap items-center justify-between gap-x-2 gap-y-1.5">
        <div className="flex min-w-0 items-baseline gap-1.5">
          <span className={cn('text-xs font-semibold uppercase', isToday ? 'text-accent' : 'text-ink-3')}>{fmtWeekdayShort(day.date).replace('.', '')}</span>
          <span className={cn('num text-lg leading-none font-semibold', isToday ? 'text-ink' : 'text-ink-2')}>{p?.d}</span>
          {isToday && <span className="chip h-5 w-fit bg-accent/15 px-2 text-[10px] text-accent">{t('plan.view.today')}</span>}
        </div>
        <span className="flex flex-none items-center">
          <button type="button" className="icon-btn size-8" onClick={() => onAdd(day.date)} aria-label={t('plan.view.planOn', { date: fmtDateLong(day.date) })}>
            <Plus className="size-4" />
          </button>
          <Popover
            trigger={(p) => (
              <button {...p} type="button" className="icon-btn size-8" aria-label={t('plan.view.moreActions', { date: fmtDateLong(day.date) })}>
                <MoreHorizontal className="size-4" />
              </button>
            )}
            panelClassName="w-60"
          >
            {(close) => (
              <>
                <MenuItem icon={<TriangleAlert />} onSelect={() => (close(), onEvent({ date: day.date, event: null }))}>
                  {t('plan.view.reportEvent')}
                </MenuItem>
                {day.date >= today && (
                  <MenuItem icon={<Wand2 />} onSelect={() => (close(), onEvent({ date: day.date, event: null, adaptOnly: true }))}>
                    {t('plan.view.adaptPlan')}
                  </MenuItem>
                )}
              </>
            )}
          </Popover>
        </span>
      </header>
      {(events.length > 0 || goal) && (
        <div className="mb-2 flex flex-wrap gap-1">
          {goal && (
            <span className="chip h-6 bg-violet/12 px-2 text-[11px] text-violet" title={goal.title}>
              <Flag className="size-3" aria-hidden="true" /> <span className="max-w-[9rem] truncate">{goal.title}</span>
            </span>
          )}
          {events.map((e) => (
            <EventChip key={e.id} e={e} onOpen={(ev) => onEvent({ date: day.date, event: ev })} />
          ))}
        </div>
      )}
      {empty ? (
        <p className="rounded-xl border border-dashed border-line px-2 py-3 text-center text-xs text-ink-3">{t('plan.view.nothing')}</p>
      ) : (
        <div className={cn('grid min-w-0 grid-cols-1 gap-2', layout === 'row' && 'sm:grid-cols-2 lg:grid-cols-3')}>
          {day.planned.map((s) => (
            <div key={s.id} data-week-session-id={s.id} className={cn('relative min-w-0 rounded-xl', dragging && overSessionId === s.id && 'ring-2 ring-accent ring-offset-2 ring-offset-surface')}>
              <PlannedSessionCard
                session={s}
                compact={compact}
                week
                doneActivity={s.match?.activityId ? (byId.get(s.match.activityId) ?? null) : null}
                onEdit={() => onEdit(s)}
                onDelete={() => onDelete(s)}
                onOpen={() => onOpen(s)}
                dragHandle={
                  <DragHandle
                    session={s}
                    sourceDate={day.date}
                    dragging={dragging && dragSessionId === s.id}
                    onPointerDown={onPointerDown}
                    onHandleKeyDown={onHandleKeyDown}
                  />
                }
                extra={isMorphCandidate(s, today) ? <MorphTrigger session={s} today={today} /> : undefined}
              />
            </div>
          ))}
          {extras.map((a) => (
            <DoneActivityRow key={a.id} activity={a} extra={a.planStatus !== 'done' && a.planStatus !== 'partial'} />
          ))}
        </div>
      )}
      {isOver && (
        <div className="pointer-events-none absolute inset-0 rounded-2xl bg-accent/[0.03]" aria-hidden="true" />
      )}
    </section>
  )
}

/** Planning week board: desktop drag-and-drop and mobile long-press, with conflict previews and keyboard support. */
export function WeekBoard({ days, today, dropMode, eventsOf, goalsByDate, onAdd, onEdit, onDelete, onOpen, onEvent, onDrop }: WeekBoardProps) {
  const { toast } = useToast()
  const [drag, setDrag] = useState<DragState | null>(null)
  const dragRef = useRef<DragState | null>(null)
  const pendingRef = useRef<Pending | null>(null)

  const setDragBoth = (d: DragState | null) => {
    dragRef.current = d
    setDrag(d)
  }

  const dayByDate = (date: string | null | undefined) => days.find((d) => d.date === date)
  const sessionById = (id: number | null | undefined) => {
    if (id == null) return null
    for (const d of days) {
      const found = d.planned.find((p) => p.id === id)
      if (found) return found
    }
    return null
  }

  const conflictsForTarget = (session: PlannedSession, sourceDate: string, targetDate: string, targetSession: PlannedSession | null, mode: DropMode): ConflictCode[] => {
    const targetDay = dayByDate(targetDate)
    return conflictsFor({
      mode,
      session,
      sourceDate,
      targetDate,
      targetSession,
      targetHasEvent: eventsOf(targetDate).length > 0,
      sourceHasEvent: eventsOf(sourceDate).length > 0,
      targetPlannedCount: targetDay ? targetDay.planned.filter((p) => p.id !== session.id).length : 0,
      today,
    })
  }

  const targetAt = (x: number, y: number) => {
    const els = document.elementsFromPoint(x, y)
    const dayEl = els.map((el) => el.closest<HTMLElement>('[data-week-day]')).find(Boolean)
    if (!dayEl) return null
    const date = dayEl.dataset.weekDay ?? null
    const sesEl = els.map((el) => el.closest<HTMLElement>('[data-week-session-id]')).find((el) => el && dayEl.contains(el))
    const raw = sesEl?.dataset.weekSessionId
    const sessionId = raw ? Number(raw) : null
    return { date, sessionId: sessionId && Number.isFinite(sessionId) ? sessionId : null }
  }

  const modeForFlags = (e: { ctrlKey?: boolean; metaKey?: boolean; shiftKey?: boolean } | null): DropMode => {
    if (!e) return dropMode
    if (e.ctrlKey || e.metaKey) return 'copy'
    if (e.shiftKey) return 'swap'
    return dropMode
  }

  const updateAt = (x: number, y: number, base: DragState, mode: DropMode) => {
    const target = targetAt(x, y)
    const targetDate = target?.date ?? null
    const targetSession = targetDate ? (target?.sessionId ? sessionById(target.sessionId) : null) : null
    const conflicts = targetDate ? conflictsForTarget(base.session, base.sourceDate, targetDate, targetSession, mode) : []
    const next: DragState = { ...base, x, y, mode, overDate: targetDate, overSessionId: target?.sessionId ?? null, conflicts }
    setDragBoth(next)
    if (typeof window !== 'undefined') {
      if (y < 80) window.scrollBy(0, -12)
      else if (y > window.innerHeight - 120) window.scrollBy(0, 12)
    }
  }

  const activate = (session: PlannedSession, sourceDate: string, x: number, y: number) => {
    const p = pendingRef.current
    if (p?.timer) window.clearTimeout(p.timer)
    pendingRef.current = null
    const target = targetAt(x, y)
    const targetSession = target?.sessionId ? sessionById(target.sessionId) : null
    const base: DragState = {
      session,
      sourceDate,
      mode: dropMode,
      x,
      y,
      overDate: target?.date ?? null,
      overSessionId: target?.sessionId ?? null,
      conflicts: target?.date ? conflictsForTarget(session, sourceDate, target.date, targetSession, dropMode) : [],
      keyboard: false,
    }
    setDragBoth(base)
  }

  const onPointerDown = (e: ReactPointerEvent<HTMLButtonElement>, session: PlannedSession, sourceDate: string) => {
    if (e.pointerType === 'mouse' && e.button !== 0) return
    if (dragRef.current) return
    e.preventDefault()
    try {
      e.currentTarget.setPointerCapture(e.pointerId)
    } catch {
      /* capture is best-effort (jsdom) */
    }
    const touch = e.pointerType !== 'mouse'
    const pending: Pending = { session, sourceDate, pointerId: e.pointerId, startX: e.clientX, startY: e.clientY, lastX: e.clientX, lastY: e.clientY, touch, timer: null }
    if (touch) {
      pending.timer = window.setTimeout(() => {
        if (pendingRef.current === pending) activate(pending.session, pending.sourceDate, pending.lastX, pending.lastY)
      }, 350)
    }
    pendingRef.current = pending
  }

  const movePointer = (x: number, y: number, flags: { ctrlKey?: boolean; metaKey?: boolean; shiftKey?: boolean }) => {
    const p = pendingRef.current
    const active = dragRef.current
    if (active) {
      updateAt(x, y, active, modeForFlags(flags))
      return
    }
    if (!p) return
    p.lastX = x
    p.lastY = y
    const dist = Math.hypot(x - p.startX, y - p.startY)
    if (p.touch) {
      if (dist > 10 && p.timer) {
        window.clearTimeout(p.timer)
        pendingRef.current = null
      }
    } else if (dist > 5) {
      activate(p.session, p.sourceDate, x, y)
    }
  }

  const clearPending = () => {
    if (pendingRef.current?.timer) window.clearTimeout(pendingRef.current.timer)
    pendingRef.current = null
  }

  const cancelDrag = () => {
    clearPending()
    setDragBoth(null)
  }

  const dropResolved = (targetDate: string | null, targetSession: PlannedSession | null, mode: DropMode) => {
    const active = dragRef.current
    if (!active) return
    if (!targetDate) {
      cancelDrag()
      return
    }
    const conflicts = conflictsForTarget(active.session, active.sourceDate, targetDate, targetSession, mode)
    if (conflicts.includes('sameDay')) {
      toast({ tone: 'info', title: t('plan.dnd.sameDay') })
      cancelDrag()
      return
    }
    if (conflicts.includes('noSwapTarget')) {
      toast({ tone: 'info', title: t('plan.dnd.noTarget') })
      cancelDrag()
      return
    }
    const drop = { session: active.session, sourceDate: active.sourceDate, targetDate, targetSession, mode, conflicts }
    cancelDrag()
    onDrop(drop)
  }

  const dropAt = (x: number, y: number, mode: DropMode) => {
    const active = dragRef.current
    if (!active) return
    const target = targetAt(x, y)
    const targetDate = target?.date ?? active.overDate
    const targetSession = target?.sessionId ? sessionById(target.sessionId) : sessionById(active.overSessionId)
    dropResolved(targetDate, targetSession, mode)
  }

  const upPointer = (x: number, y: number, flags: { ctrlKey?: boolean; metaKey?: boolean; shiftKey?: boolean }) => {
    const active = dragRef.current
    if (active) {
      dropAt(x, y, modeForFlags(flags))
      return
    }
    cancelDrag()
  }

  const pointerHandlersRef = useRef({ move: movePointer, up: upPointer })
  pointerHandlersRef.current = { move: movePointer, up: upPointer }

  const startKeyboard = (session: PlannedSession, sourceDate: string) => {
    const x = typeof window !== 'undefined' ? Math.max(16, window.innerWidth / 2 - 140) : 16
    const y = 88
    const base: DragState = { session, sourceDate, mode: dropMode, x, y, overDate: sourceDate, overSessionId: null, conflicts: [], keyboard: true }
    setDragBoth(base)
  }

  const moveKeyboard = (key: string) => {
    const active = dragRef.current
    if (!active?.keyboard) return
    const idx = days.findIndex((d) => d.date === active.overDate)
    const delta = key === 'ArrowLeft' || key === 'ArrowUp' ? -1 : 1
    const next = days[Math.min(days.length - 1, Math.max(0, (idx === -1 ? 0 : idx) + delta))]
    if (!next) return
    const targetSession = active.mode === 'swap' ? (next.planned.find((p) => p.id !== active.session.id) ?? null) : null
    const conflicts = conflictsForTarget(active.session, active.sourceDate, next.date, targetSession, active.mode)
    const overSessionId = targetSession?.id ?? null
    const snapshot = elementPosition(active.session.id)
    setDragBoth({ ...active, overDate: next.date, overSessionId, conflicts, x: snapshot?.x ?? active.x, y: snapshot?.y ?? active.y })
  }

  const elementPosition = (sessionId: number) => {
    if (typeof document === 'undefined') return null
    const el = document.querySelector<HTMLElement>(`[data-week-session-id="${sessionId}"]`)
    const r = el?.getBoundingClientRect()
    return r ? { x: r.left, y: r.bottom + 6 } : null
  }

  const onHandleKeyDown = (e: ReactKeyboardEvent<HTMLButtonElement>, session: PlannedSession, sourceDate: string) => {
    const active = dragRef.current
    if (e.key === ' ' || e.key === 'Enter') {
      e.preventDefault()
      if (!active) startKeyboard(session, sourceDate)
      else if (active.keyboard) dropResolved(active.overDate, sessionById(active.overSessionId), active.mode)
      return
    }
    if (!active?.keyboard) return
    if (e.key === 'Escape') {
      e.preventDefault()
      cancelDrag()
    } else if (['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'].includes(e.key)) {
      e.preventDefault()
      moveKeyboard(e.key)
    }
  }

  useEffect(() => {
    const onMove = (e: PointerEvent) => {
      if (!dragRef.current && !pendingRef.current) return
      if (e.cancelable) e.preventDefault()
      pointerHandlersRef.current.move(e.clientX, e.clientY, e)
    }
    const onUp = (e: PointerEvent) => {
      if (!dragRef.current && !pendingRef.current) return
      pointerHandlersRef.current.up(e.clientX, e.clientY, e)
    }
    const onCancel = () => {
      if (dragRef.current || pendingRef.current) cancelDrag()
    }
    window.addEventListener('pointermove', onMove, { passive: false })
    window.addEventListener('pointerup', onUp)
    window.addEventListener('pointercancel', onCancel)
    return () => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
      window.removeEventListener('pointercancel', onCancel)
      clearPending()
    }
    // Handlers read live values through refs, so the listeners mount once.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const overSession = drag?.overSessionId ? sessionById(drag.overSessionId) : null
  const ghostTarget = drag ? (drag.mode === 'swap' ? (overSession ? t('plan.dnd.ghostSwap', { title: overSession.title }) : t('plan.dnd.swapHere')) : drag.overDate ? t(drag.mode === 'copy' ? 'plan.dnd.ghostCopy' : 'plan.dnd.ghostMove', { date: fmtDateLong(drag.overDate) }) : t('plan.dnd.mode')) : ''
  const conflictText = drag?.conflicts.length ? drag.conflicts.map((c) => t(`plan.dnd.conflicts.${c}`)).join(' · ') : ''
  const liveText = drag ? `${t('plan.dnd.grabbed', { title: drag.session.title })} ${ghostTarget}${conflictText ? ` · ${conflictText}` : ''}` : ''

  return (
    <>
      <div className="hidden gap-3 xl:grid xl:grid-cols-7">
        {days.map((d) => (
          <DayBlock
            key={d.date}
            day={d}
            today={today}
            layout="column"
            events={eventsOf(d.date)}
            goal={goalsByDate.get(d.date) ?? null}
            onAdd={onAdd}
            onEdit={onEdit}
            onDelete={onDelete}
            onOpen={onOpen}
            onEvent={onEvent}
            dragging={drag !== null}
            dragSessionId={drag?.session.id ?? null}
            overDate={drag?.overDate ?? null}
            overSessionId={drag?.overSessionId ?? null}
            onPointerDown={onPointerDown}
            onHandleKeyDown={onHandleKeyDown}
          />
        ))}
      </div>
      <div className="space-y-3 xl:hidden">
        {days.map((d) => (
          <DayBlock
            key={d.date}
            day={d}
            today={today}
            layout="row"
            events={eventsOf(d.date)}
            goal={goalsByDate.get(d.date) ?? null}
            onAdd={onAdd}
            onEdit={onEdit}
            onDelete={onDelete}
            onOpen={onOpen}
            onEvent={onEvent}
            dragging={drag !== null}
            dragSessionId={drag?.session.id ?? null}
            overDate={drag?.overDate ?? null}
            overSessionId={drag?.overSessionId ?? null}
            onPointerDown={onPointerDown}
            onHandleKeyDown={onHandleKeyDown}
          />
        ))}
      </div>
      {drag &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            data-drag-ghost
            className="glass-bar pointer-events-none fixed top-0 left-0 z-[80] w-max max-w-[min(22rem,calc(100vw-2rem))] rounded-2xl px-3 py-2 shadow-xl"
            style={{
              transform: `translate3d(${Math.max(8, Math.min(drag.x + 16, window.innerWidth - 360))}px, ${Math.max(8, Math.min(drag.y + 16, window.innerHeight - 120))}px, 0)`,
            }}
            aria-hidden="true"
          >
            <p className="flex items-center gap-1.5 text-xs font-semibold text-ink">
              <GripVertical className="size-3.5 flex-none text-accent" /> {drag.session.title || t('plan.card.session')}
            </p>
            <p className="mt-0.5 text-[11px] text-ink-2">{ghostTarget}</p>
            {conflictText && (
              <p className="mt-0.5 flex items-start gap-1 text-[11px] text-warn">
                <TriangleAlert className="mt-0.5 size-3 flex-none" aria-hidden="true" /> {conflictText}
              </p>
            )}
          </div>,
          document.body,
        )}
      <p className="sr-only" aria-live="assertive">
        {liveText}
      </p>
    </>
  )
}
