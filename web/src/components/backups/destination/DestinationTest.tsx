import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  CircleDashedGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import type { BackupTargetCheckStep } from '@/queries/backupTargetCheck'
import type { DestinationCheck } from './useDestinationCheck'

const STEP_ICON = {
  ok: CircleCheckGlassIcon,
  failed: CircleXGlassIcon,
  skipped: CircleDashedGlassIcon,
}

const STEP_TONE: Record<BackupTargetCheckStep['status'], string> = {
  ok: 'text-tone-success',
  failed: 'text-destructive',
  skipped: 'text-muted-foreground',
}

/** DestinationTest shows each named step of the last test and what went wrong. */
export function DestinationTest({
  check,
}: Readonly<{ check: DestinationCheck }>) {
  const { t } = useTranslation('backups')
  const { report } = check
  return (
    <div aria-live="polite" className="space-y-2 empty:hidden">
      {check.testing ? (
        <p className="text-sm text-muted-foreground">
          {t('destinationTest.testing')}
        </p>
      ) : null}
      {check.stale ? (
        <p className="text-sm text-muted-foreground">
          {t('destinationTest.stale')}
        </p>
      ) : null}
      {report ? (
        <div className="space-y-2 rounded-lg border border-border px-3 py-2">
          <p
            className={cn(
              'text-sm font-medium',
              report.ok ? 'text-tone-success' : 'text-destructive',
            )}
          >
            {report.ok
              ? t('destinationTest.passed', { ms: report.latency_ms })
              : (report.message ?? t('destinationTest.failed'))}
          </p>
          <ul className="flex flex-wrap gap-x-4 gap-y-1">
            {report.steps.map((step) => {
              const Icon = STEP_ICON[step.status]
              return (
                <li
                  key={step.name}
                  className="flex items-center gap-1.5 text-xs"
                >
                  <Icon
                    aria-hidden="true"
                    className={cn('size-4', STEP_TONE[step.status])}
                  />
                  <span>{t(`destinationTest.steps.${step.name}`)}</span>
                  <span className="sr-only">
                    {t(`destinationTest.status.${step.status}`)}
                  </span>
                </li>
              )
            })}
          </ul>
        </div>
      ) : null}
      {check.error ? (
        <p role="alert" className="text-sm text-destructive">
          {check.error.message}
        </p>
      ) : null}
    </div>
  )
}

// ref: 8807a97f33b6
