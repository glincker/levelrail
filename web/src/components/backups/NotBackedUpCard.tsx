import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { useFixForCheck } from '../../queries/fixit'
import type { BackupCoverage, CoverageGap } from '../../types/backupCoverage'
import { FixAction } from '../fixit/FixAction'

const ACTION = buttonVariants({ size: 'sm', variant: 'outline' })

function SetUpLink() {
  const { t } = useTranslation('backupGaps')
  return (
    <Link to="/settings/control-plane-backup" className={ACTION}>
      {t('setUp')}
    </Link>
  )
}

function EnableControlPlaneBackups() {
  const fix = useFixForCheck('control_plane_dr')
  return fix ? <FixAction fix={fix} compact /> : <SetUpLink />
}

function GapAction({ gap }: { gap: CoverageGap }) {
  const { t } = useTranslation('backupGaps')
  if (gap.action === 'enable') return <EnableControlPlaneBackups />
  if (gap.kind === 'control_plane') return <SetUpLink />
  if (gap.kind === 'external_app' && gap.name) {
    return (
      <Link
        to="/external-apps/$name"
        params={{ name: gap.name }}
        className={ACTION}
      >
        {t('review')}
      </Link>
    )
  }
  return null
}

/** NotBackedUpCard lists everything no schedule covers, each with its fix. */
export function NotBackedUpCard({
  coverage,
  onProtectAll,
}: {
  coverage: BackupCoverage
  onProtectAll: () => void
}) {
  const { t } = useTranslation('backupGaps')
  const gaps = coverage.gaps ?? []
  const count = coverage.summary.unprotected
  if (gaps.length === 0 && count === 0) return null
  return (
    <section
      aria-label={t('title')}
      className="space-y-2 rounded-lg border border-border p-4"
    >
      <h2 className="flex items-center gap-2 text-sm font-semibold text-foreground">
        <TriangleAlertGlassIcon
          className="text-tone-warning"
          size="1.4em"
          aria-hidden="true"
        />
        {t('title')}
      </h2>
      <ul className="divide-y divide-border">
        {count > 0 ? (
          <li className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm">
            <span>{t('unscheduled', { count })}</span>
            {coverage.targets.length > 0 ? (
              <Button size="sm" onClick={onProtectAll}>
                {t('schedule')}
              </Button>
            ) : (
              <Link to="/settings/backup-targets" className={ACTION}>
                {t('addDestination')}
              </Link>
            )}
          </li>
        ) : null}
        {gaps.map((gap) => (
          <li
            key={`${gap.kind}/${gap.name ?? ''}`}
            className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm"
          >
            <span className="min-w-0 break-words">
              <strong>{gap.name ?? t('controlPlane')}</strong>{' '}
              <span className="text-muted-foreground">
                {t(`reason.${gap.reason}`)}
              </span>
            </span>
            <GapAction gap={gap} />
          </li>
        ))}
      </ul>
    </section>
  )
}

// ref: 808fa4da79b7
