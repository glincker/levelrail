import {
  SelectedMark,
  selectableCardClass,
} from '@/components/ui/selectable-card'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { TargetSetupForm } from './TargetSetupForm'

const STEPS = ['destination', 'schedule', 'verify'] as const

/** FirstRunSetup walks a fresh install from no destination to a verified backup. */
export function FirstRunSetup() {
  const { t } = useTranslation('backups')
  // The palette links to readiness-title, so the anchor exists before any backup.
  return (
    <section
      id="readiness-title"
      className="space-y-5 rounded-lg border border-border p-4 sm:p-6"
      aria-label={t('firstRun.title')}
    >
      <ol className="grid gap-2 sm:grid-cols-3">
        {STEPS.map((step, i) => (
          <li
            key={step}
            aria-current={i === 0 ? 'step' : undefined}
            className={cn(
              'rounded-md px-3 py-2 text-sm',
              selectableCardClass(i === 0),
            )}
          >
            <SelectedMark selected={i === 0} />
            <span className="block font-medium">
              {i + 1}. {t(`firstRun.step.${step}.title`)}
            </span>
            <span className="block text-xs text-muted-foreground">
              {t(`firstRun.step.${step}.hint`)}
            </span>
          </li>
        ))}
      </ol>
      <TargetSetupForm onCreated={() => undefined} />
    </section>
  )
}
