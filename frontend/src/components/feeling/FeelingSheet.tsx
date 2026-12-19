import { useEffect, useState } from 'react'
import { useActivities, useActivityView } from '../../api/queries'
import { capitalize, fmtKm, fmtRelative } from '../../lib/format'
import { ui, useUi } from '../../state/ui'
import { Dialog } from '../ui/Dialog'
import { EmptyState, Spinner } from '../ui/Misc'
import { FeelingForm } from './FeelingForm'
import { PlannedFeedbackForm, SessionFeedbackForm } from './SessionFeedbackForm'
import { t } from '../../i18n'

/** Global bottom sheet: quick session feedback by default, full detailed form on demand. */
export function FeelingSheet() {
  const open = useUi((s) => s.feelingOpen)
  const selected = useUi((s) => s.selectedActivityId)
  const planned = useUi((s) => s.feedbackPlanned)
  const plannedOnly = planned !== null && planned.activityId == null
  const list = useActivities({}, open && selected === null && !plannedOnly)
  const first = list.data?.pages[0]?.items ?? []
  const fallback = (first.find((a) => a.isRunning) ?? first[0])?.id ?? null
  const id = planned?.activityId ?? selected ?? fallback
  const view = useActivityView(open && !plannedOnly && id !== null ? id : null)
  const v = view.data && view.data.activity.id === id ? view.data : null
  const [detailed, setDetailed] = useState(false)

  useEffect(() => {
    if (!open) setDetailed(false)
  }, [open])

  const title = plannedOnly ? t('session.feeling.plannedFeedback') : detailed ? t('session.feeling.sheetTitle') : t('session.feeling.feedbackTitle')
  const description = plannedOnly
    ? `${planned.title} · ${planned.date}`
    : v
      ? `${v.activity.name} · ${capitalize(fmtRelative(v.activity.startLocal))}${v.activity.distanceM ? ` · ${fmtKm(v.activity.distanceM)}` : ''}`
      : t('session.feeling.lastSession')

  return (
    <Dialog open={open} onClose={ui.closeFeeling} title={title} description={description}>
      {plannedOnly ? (
        <PlannedFeedbackForm
          plannedId={planned.plannedId}
          defaultStatus={planned.feedbackStatus}
          defaultNote={planned.feedbackNote}
          defaultPainDuring={planned.feedbackPainDuring ?? null}
          defaultPainCold={planned.feedbackPainCold ?? null}
          onSaved={ui.closeFeeling}
        />
      ) : v ? (
        detailed ? (
          <div className="space-y-3">
            <button type="button" className="btn btn-ghost h-9 min-h-9 px-3 text-xs" onClick={() => setDetailed(false)}>
              ← {t('session.feeling.feedbackBack')}
            </button>
            <FeelingForm activityId={v.activity.id} date={v.activity.date} notes={v.notes} onSaved={ui.closeFeeling} stickyActions />
          </div>
        ) : (
          <SessionFeedbackForm key={v.activity.id} activityId={v.activity.id} notes={v.notes} onSaved={ui.closeFeeling} onDetailed={() => setDetailed(true)} />
        )
      ) : open && list.isSuccess && id === null ? (
        <EmptyState title={t('session.feeling.noSession')}>{t('session.feeling.noSessionHint')}</EmptyState>
      ) : (
        <div className="grid min-h-40 place-items-center">
          <Spinner label={t('session.feeling.loadingSession')} />
        </div>
      )}
    </Dialog>
  )
}
