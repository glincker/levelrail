import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArchiveGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type { BackupsSummary } from '../../queries/fleetSummaries'
import { FillBar } from '../kit/FillBar'
import { RelativeTime } from '../kit/RelativeTime'
import type { Tone } from '../kit/tone'
import { Card, Dot } from './parts'

export function BackupsCard({
  summary,
  failed,
  targets,
}: Readonly<{
  summary?: BackupsSummary
  failed: boolean
  targets?: number
}>) {
  const { t } = useTranslation('homelab')
  const rows: { id: string; count: number; tone: Tone }[] = summary
    ? [
        { id: 'failing', count: summary.failing, tone: 'danger' },
        { id: 'neverRan', count: summary.never_ran, tone: 'warning' },
        { id: 'unprotected', count: summary.unprotected, tone: 'warning' },
        { id: 'unverified', count: summary.unverified, tone: 'neutral' },
      ]
    : []
  return (
    <Card label={t('backups')}>
      <div className="flex items-center gap-2">
        <ArchiveGlassIcon className="size-6 shrink-0" aria-hidden="true" />
        <h2 className="flex-1 font-semibold">{t('backups')}</h2>
        {targets !== undefined ? (
          <span className="text-xs text-muted-foreground">
            {t('targets', { count: targets })}
          </span>
        ) : null}
      </div>
      {!summary ? (
        <p className="text-muted-foreground">
          {t(failed ? 'notLoaded' : 'checking')}
        </p>
      ) : summary.total === 0 ? (
        <p className="text-muted-foreground">{t('noBackups')}</p>
      ) : (
        <>
          <p>
            <span className="text-2xl font-semibold tabular-nums">
              {summary.protected}/{summary.total}
            </span>{' '}
            <span className="text-muted-foreground">{t('protected')}</span>
          </p>
          <FillBar
            value={(summary.protected / summary.total) * 100}
            label={t('protected')}
            tone={summary.failing > 0 ? 'danger' : 'success'}
          />
          <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs">
            {rows
              .filter((r) => r.count > 0)
              .map((r) => (
                <li key={r.id} className="flex items-center gap-1.5">
                  <Dot tone={r.tone} />
                  {t(`backup.${r.id}`, { count: r.count })}
                </li>
              ))}
          </ul>
          {summary.last_success_at ? (
            <p className="text-xs text-muted-foreground">
              {t('lastSuccess')} <RelativeTime at={summary.last_success_at} />
            </p>
          ) : null}
        </>
      )}
      <div className="mt-auto flex flex-wrap gap-2">
        <Link to="/backups" className={cn(buttonVariants({ size: 'sm' }))}>
          {t('openBackups')}
        </Link>
        <Link
          to="/settings/backup-targets"
          className={cn(buttonVariants({ size: 'sm', variant: 'outline' }))}
        >
          {t('add.target')}
        </Link>
      </div>
    </Card>
  )
}

// ref: 8a1858f07eea
