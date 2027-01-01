import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Display } from '@/components/ui/typography'
import type { CoverageRow } from '../../../types/backupCoverage'
import { RestoreButton } from '../restore/RestoreButton'
import { verdict } from './todayModel'

/** BackupVerdict answers one question: could we restore right now. */
export function BackupVerdict({ rows }: { rows: CoverageRow[] }) {
  const { t } = useTranslation('backupsToday')
  const { total, proven, worst } = verdict(rows)
  const Icon = worst ? TriangleAlertGlassIcon : CheckGlassIcon
  const percent = total === 0 ? 0 : Math.round((proven / total) * 100)
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-lg border border-border bg-card px-4 py-3">
      <Icon className="size-8 shrink-0" aria-hidden="true" />
      <div className="min-w-0 flex-1">
        <Display as="h2" size="section" id="readiness-title">
          {t('verdict.heading', { count: total, proven })}
        </Display>
        <p className="text-sm text-muted-foreground">
          {worst
            ? t(`verdict.worst.${worst.status}`, { count: worst.count })
            : t('verdict.allGood')}
        </p>
      </div>
      <RestoreButton rows={rows} variant="default" />
      <svg
        viewBox="0 0 36 36"
        className="size-11 shrink-0 -rotate-90"
        aria-hidden="true"
      >
        <circle
          cx="18"
          cy="18"
          r="15"
          fill="none"
          strokeWidth="4"
          className="stroke-muted"
        />
        <circle
          cx="18"
          cy="18"
          r="15"
          fill="none"
          strokeWidth="4"
          pathLength="100"
          strokeDasharray={`${String(percent)} 100`}
          className={worst ? 'stroke-tone-warning' : 'stroke-tone-success'}
        />
      </svg>
    </div>
  )
}

// ref: 1b2e04f1e648
