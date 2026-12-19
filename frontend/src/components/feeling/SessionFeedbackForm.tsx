import { Check, ChevronDown, Loader2 } from 'lucide-react'
import { useState } from 'react'
import { useSaveNotes, useSaveSessionFeedback, useShoes } from '../../api/queries'
import type { ActivityNotes, ActivityNotesInput, MatchStatus, SessionFeedbackInput } from '../../api/types'
import { cn } from '../../lib/cn'
import { fmtNumber } from '../../lib/format'
import { MATCH_STATUS, SHOE_TYPE_LABEL } from '../../lib/labels'
import { Field } from '../ui/Field'
import { InlineError } from '../ui/Misc'
import { useToast } from '../ui/Toast'
import { PainScale } from './PainScale'
import { t } from '../../i18n'

const STATUSES: MatchStatus[] = ['done', 'partial', 'missed', 'extra']

const statusOf = (raw: string | undefined | null): MatchStatus => (raw && (STATUSES as string[]).includes(raw) ? (raw as MatchStatus) : 'done')

interface SessionFeedbackFormProps {
  activityId: number
  notes: ActivityNotes
  onSaved?: () => void
  onDetailed?: () => void
}

/** Express session feedback: status, pain during / next morning, RPE, shoe and note in one short sheet. */
export function SessionFeedbackForm({ activityId, notes, onSaved, onDetailed }: SessionFeedbackFormProps) {
  const shoes = useShoes()
  const saveFeedback = useSaveSessionFeedback()
  const clearNotes = useSaveNotes(activityId)
  const { toast } = useToast()
  const initial = {
    status: statusOf(notes.feedbackStatus),
    painDuring: notes.painDuring,
    painNext: notes.painNextMorning,
    rpe: notes.rpe,
    shoeId: notes.shoeId,
    note: notes.note ?? '',
  }
  const [form, setForm] = useState(initial)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const set = <K extends keyof typeof form>(k: K, v: (typeof form)[K]) => setForm((f) => ({ ...f, [k]: v }))
  const activeShoes = (shoes.data ?? []).filter((s) => !s.retired || s.id === form.shoeId)
  const dirty = JSON.stringify(form) !== JSON.stringify(initial)

  const submit = async () => {
    setBusy(true)
    setError(null)
    try {
      const cleared: ActivityNotesInput = {}
      if (notes.painDuring !== null && form.painDuring === null) cleared.painDuring = null
      if (notes.painNextMorning !== null && form.painNext === null) cleared.painNextMorning = null
      if (notes.rpe !== null && form.rpe === null) cleared.rpe = null
      if (notes.shoeId !== null && form.shoeId === null) cleared.shoeId = null
      if (Object.keys(cleared).length > 0) await clearNotes.mutateAsync(cleared)
      const body: SessionFeedbackInput = { activityId, status: form.status, note: form.note }
      if (form.painDuring !== null) body.painDuring = form.painDuring
      if (form.painNext !== null) body.painNextMorning = form.painNext
      if (form.rpe !== null) body.rpe = form.rpe
      if (form.shoeId !== null) body.shoeId = form.shoeId
      await saveFeedback.mutateAsync(body)
      toast({ title: t('session.feeling.feedbackSaved') })
      onSaved?.()
    } catch (e) {
      setError(e instanceof Error ? e.message : t('session.feeling.saveFailed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        void submit()
      }}
    >
      <fieldset>
        <legend className="mb-1.5 text-sm font-medium text-ink-2">{t('session.feeling.feedbackStatus')}</legend>
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4" role="radiogroup" aria-label={t('session.feeling.feedbackStatus')}>
          {STATUSES.map((s) => {
            const on = form.status === s
            return (
              <button
                key={s}
                type="button"
                role="radio"
                aria-checked={on}
                onClick={() => set('status', s)}
                className={cn(
                  'flex h-11 items-center justify-center gap-1.5 rounded-xl border text-sm font-medium transition-colors',
                  on ? 'border-transparent bg-accent text-on-accent' : 'border-line text-ink-2 hover:bg-track',
                )}
              >
                {on && <Check className="size-4" aria-hidden="true" />}
                {MATCH_STATUS[s].label}
              </button>
            )
          })}
        </div>
      </fieldset>

      <div className="grid gap-2.5 sm:grid-cols-2">
        <PainScale label={t('session.feeling.during')} value={form.painDuring} onChange={(v) => set('painDuring', v)} />
        <PainScale label={t('session.feeling.nextMorning')} value={form.painNext} onChange={(v) => set('painNext', v)} hint={t('session.feeling.nextMorningHint')} />
      </div>

      <fieldset>
        <legend className="mb-1.5 text-sm font-medium text-ink-2">{t('session.feeling.rpe')}</legend>
        <div className="grid grid-cols-5 gap-1.5 sm:grid-cols-10" role="radiogroup" aria-label={t('session.feeling.rpeAria')}>
          {Array.from({ length: 10 }, (_, i) => i + 1).map((v) => {
            const on = form.rpe === v
            return (
              <button
                key={v}
                type="button"
                role="radio"
                aria-checked={on}
                onClick={() => set('rpe', on ? null : v)}
                className={cn(
                  'num h-10 rounded-xl border text-sm font-semibold transition-colors',
                  on ? 'border-transparent bg-accent text-on-accent' : 'border-line text-ink-2 hover:bg-track',
                )}
              >
                {v}
              </button>
            )
          })}
        </div>
        <p className="mt-1 text-xs text-ink-3">{t('session.feeling.rpeScale')}</p>
      </fieldset>

      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t('session.feeling.shoes')} hint={activeShoes.length === 0 ? t('session.feeling.noShoes') : undefined}>
          {(p) => (
            <div className="relative">
              <select {...p} className="field" value={form.shoeId ?? ''} onChange={(e) => set('shoeId', e.target.value ? Number(e.target.value) : null)}>
                <option value="">{t('session.feeling.shoeNone')}</option>
                {activeShoes.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name} · {SHOE_TYPE_LABEL[s.type]}
                    {s.dropMm !== null ? ` · drop ${fmtNumber(s.dropMm)} mm` : ''}
                  </option>
                ))}
              </select>
              <ChevronDown className="pointer-events-none absolute top-1/2 right-3 size-4 -translate-y-1/2 text-ink-3" aria-hidden="true" />
            </div>
          )}
        </Field>
        <Field label={t('session.feeling.note')}>
          {(p) => <textarea {...p} className="field min-h-[2.75rem] resize-y sm:min-h-11" value={form.note} maxLength={2000} placeholder={t('session.feeling.notePlaceholder')} onChange={(e) => set('note', e.target.value)} />}
        </Field>
      </div>

      {error && <InlineError>{error}</InlineError>}

      <div className="flex flex-wrap items-center gap-2">
        {onDetailed && (
          <button type="button" className="btn btn-ghost h-12 px-3 text-sm" onClick={onDetailed}>
            {t('session.feeling.feedbackDetailed')}
          </button>
        )}
        <button type="submit" className="btn btn-primary h-12 flex-1" disabled={!dirty || busy}>
          {busy ? <Loader2 className="size-4 animate-spin" aria-hidden="true" /> : <Check className="size-4" aria-hidden="true" />}
          {t('session.feeling.feedbackSave')}
        </button>
      </div>
    </form>
  )
}

interface PlannedFeedbackFormProps {
  plannedId: number
  defaultStatus?: string | null
  defaultNote?: string
  defaultPainDuring?: number | null
  defaultPainCold?: number | null
  onSaved?: () => void
}

/** Feedback for a planned session with no realized activity (done / partial / missed / extra). */
export function PlannedFeedbackForm({ plannedId, defaultStatus, defaultNote = '', defaultPainDuring = null, defaultPainCold = null, onSaved }: PlannedFeedbackFormProps) {
  const saveFeedback = useSaveSessionFeedback()
  const { toast } = useToast()
  const initialStatus: MatchStatus = defaultStatus && (STATUSES as string[]).includes(defaultStatus) ? (defaultStatus as MatchStatus) : 'missed'
  const initial = { status: initialStatus, painDuring: defaultPainDuring, painCold: defaultPainCold, note: defaultNote }
  const [form, setForm] = useState(initial)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const set = <K extends keyof typeof form>(k: K, v: (typeof form)[K]) => setForm((f) => ({ ...f, [k]: v }))
  const dirty = JSON.stringify(form) !== JSON.stringify(initial)

  const submit = async () => {
    setBusy(true)
    setError(null)
    try {
      const body: SessionFeedbackInput = { plannedId, status: form.status, note: form.note }
      if (form.painDuring !== null) body.painDuring = form.painDuring
      if (form.painCold !== null) body.painCold = form.painCold
      await saveFeedback.mutateAsync(body)
      toast({ title: t('session.feeling.feedbackSaved') })
      onSaved?.()
    } catch (e) {
      setError(e instanceof Error ? e.message : t('session.feeling.saveFailed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        void submit()
      }}
    >
      <fieldset>
        <legend className="mb-1.5 text-sm font-medium text-ink-2">{t('session.feeling.plannedStatus')}</legend>
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4" role="radiogroup" aria-label={t('session.feeling.plannedStatus')}>
          {STATUSES.map((s) => {
            const on = form.status === s
            return (
              <button
                key={s}
                type="button"
                role="radio"
                aria-checked={on}
                onClick={() => set('status', s)}
                className={cn(
                  'flex h-11 items-center justify-center gap-1.5 rounded-xl border text-sm font-medium transition-colors',
                  on ? 'border-transparent bg-accent text-on-accent' : 'border-line text-ink-2 hover:bg-track',
                )}
              >
                {on && <Check className="size-4" aria-hidden="true" />}
                {MATCH_STATUS[s].label}
              </button>
            )
          })}
        </div>
      </fieldset>
      <div className="grid gap-2.5 sm:grid-cols-2">
        <PainScale label={t('session.feeling.duringSession')} value={form.painDuring} onChange={(v) => set('painDuring', v)} />
        <PainScale label={t('session.feeling.afterCold')} value={form.painCold} onChange={(v) => set('painCold', v)} hint={t('session.feeling.afterColdHint')} />
      </div>
      <Field label={t('session.feeling.note')}>
        {(p) => <textarea {...p} className="field min-h-24 resize-y" value={form.note} maxLength={2000} placeholder={t('session.feeling.plannedNotePlaceholder')} onChange={(e) => set('note', e.target.value)} />}
      </Field>
      {error && <InlineError>{error}</InlineError>}
      <div className="flex justify-end">
        <button type="submit" className="btn btn-primary h-12 flex-1" disabled={!dirty || busy}>
          {busy ? <Loader2 className="size-4 animate-spin" aria-hidden="true" /> : <Check className="size-4" aria-hidden="true" />}
          {t('session.feeling.feedbackSave')}
        </button>
      </div>
    </form>
  )
}
