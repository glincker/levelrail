import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon, CircleGlassIcon } from '@thesvg/ui-react'
import type { ControlPlaneDrChecklist } from '../queries/controlPlaneDr'

const STEPS: { key: keyof ControlPlaneDrChecklist; label: string }[] = [
  { key: 'destination_chosen', label: 'checklist.destination' },
  { key: 'recipient_set', label: 'checklist.recipient' },
  { key: 'escrow_acknowledged', label: 'checklist.escrow' },
  { key: 'drill_passed', label: 'checklist.drill' },
]

export function ControlPlaneDrChecklistView({
  checklist,
}: {
  checklist: ControlPlaneDrChecklist
}) {
  const { t } = useTranslation('controlPlaneReplica')
  const done = STEPS.filter((s) => checklist[s.key]).length
  return (
    <div>
      <p className="mb-2 text-sm font-medium text-foreground">
        {t('checklist.title', { done, total: STEPS.length })}
      </p>
      <ol className="space-y-1.5">
        {STEPS.map((s) => {
          const ok = checklist[s.key]
          const Icon = ok ? CircleCheckGlassIcon : CircleGlassIcon
          return (
            <li key={s.key} className="flex items-center gap-2 text-sm">
              <Icon
                className={
                  ok
                    ? 'size-5 shrink-0 text-emerald-600'
                    : 'size-5 shrink-0 text-muted-foreground'
                }
                aria-hidden="true"
              />
              <span
                className={ok ? 'text-foreground' : 'text-muted-foreground'}
              >
                {t(s.label)}
              </span>
              <span className="sr-only">
                {ok ? t('checklist.done') : t('checklist.notDone')}
              </span>
            </li>
          )
        })}
      </ol>
    </div>
  )
}
