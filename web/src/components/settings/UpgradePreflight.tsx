import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { preflightQueryOptions } from '../../queries/updates'
import {
  useBackupNow,
  useRecheckPreflight,
} from '../../queries/upgradeSchedule'
import { controlPlaneDrQueryOptions } from '../../queries/controlPlaneDr'
import { useIsRoot } from '../../hooks/useIsRoot'
import { formatRelativeTime } from '../../lib/relativeTime'
import { isBackupStale } from '../../lib/updateCardVerdict'
import { Button } from '../ui/button'
import { CliFallback } from './CliFallback'
import { CopyCommand } from './CopyCommand'
import { ReleaseNotes } from './ReleaseNotes'
import { UpgradeCheckRow } from './UpgradeCheckRow'
import { EdgeUpdateGuidance } from './EdgeUpdateGuidance'
import { isHeldByRunningWork } from '../../queries/runningWork'

// Shows the age of the last control plane backup, with the same staleness rule as the dashboard card.
function BackupAgeRow({ hasBackupFix }: { hasBackupFix: boolean }) {
  const { t } = useTranslation('updates')
  const { t: tDash } = useTranslation('dashboard')
  const queryClient = useQueryClient()
  const isRoot = useIsRoot()
  const dr = useQuery(controlPlaneDrQueryOptions())
  const backup = useBackupNow()
  const [now] = useState(() => Date.now())
  if (!dr.data) return null
  const lastBackupAt = dr.data.last_backup_at
  const stale = isBackupStale(lastBackupAt, now)
  const text = lastBackupAt
    ? tDash('updateCard.backupAge', {
        age: formatRelativeTime(lastBackupAt, now),
      })
    : tDash('updateCard.noBackup')
  // A failing backup check already renders its own button, so only one is shown.
  const showButton = stale && isRoot && !hasBackupFix
  return (
    <li className="flex flex-wrap items-center gap-3 text-sm">
      <span
        className={cn(
          'min-w-0 flex-1',
          stale ? 'font-medium text-tone-warning' : 'text-muted-foreground',
        )}
      >
        {text}
      </span>
      {showButton ? (
        <Button
          type="button"
          size="sm"
          className="max-sm:min-h-8"
          disabled={backup.isPending}
          onClick={() =>
            backup.mutate(undefined, {
              onSuccess: () =>
                void queryClient.invalidateQueries({
                  queryKey: controlPlaneDrQueryOptions().queryKey,
                }),
            })
          }
        >
          {backup.isPending
            ? t('preflight.fix.backingUp')
            : t('preflight.fix.backupNow')}
        </Button>
      ) : null}
      {backup.error ? (
        <span role="alert" className="block text-xs text-destructive">
          {backup.error.message}
        </span>
      ) : null}
    </li>
  )
}

export function UpgradePreflight({
  hideEdgeGuidance = false,
  hideNotes = false,
  onOpenRollback,
}: {
  hideEdgeGuidance?: boolean
  /** For pages that already show the release notes. */
  hideNotes?: boolean
  onOpenRollback?: () => void
}) {
  const { t } = useTranslation('updates')
  const { data, isPending, isError, refetch } = useQuery(
    preflightQueryOptions(),
  )
  const recheck = useRecheckPreflight()
  if (isPending) {
    return (
      <p className="text-sm text-muted-foreground">{t('preflight.running')}</p>
    )
  }
  if (isError) {
    return (
      <div className="space-y-2">
        <p className="text-sm text-muted-foreground">
          {t('preflight.unavailable')}
        </p>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => void refetch()}
        >
          {t('preflight.retry')}
        </Button>
      </div>
    )
  }
  return (
    <div className="space-y-4">
      {data.release_notes && !hideNotes ? (
        <div className="space-y-1.5">
          <p className="text-xs font-medium text-muted-foreground">
            {t('notes.title')}
          </p>
          <div className="max-h-48 overflow-auto rounded-md bg-muted px-3 py-2">
            <ReleaseNotes markdown={data.release_notes} />
          </div>
        </div>
      ) : null}
      <ul className="space-y-3" aria-label={t('preflight.checksLabel')}>
        {data.checks.map((c) => (
          <UpgradeCheckRow
            key={c.code}
            check={c}
            onOpenRollback={onOpenRollback}
          />
        ))}
        <BackupAgeRow
          hasBackupFix={data.checks.some((c) => c.fix?.action === 'backup_now')}
        />
      </ul>
      {data.blockers && data.blockers.length > 0 ? (
        <ol className="space-y-2" aria-label={t('preflight.blockersLabel')}>
          {data.blockers.map((b) => (
            <li key={b.code}>
              {b.code === 'disk_space' ? (
                <div className="space-y-2">
                  <p className="text-sm">{`${b.name}: ${b.message}`}</p>
                  <Link
                    to="/settings/cleanup"
                    className="inline-block text-sm font-medium underline underline-offset-2"
                  >
                    {t('preflight.freeDisk')}
                  </Link>
                  <CliFallback>
                    <CopyCommand label={b.name} command={b.command} />
                  </CliFallback>
                </div>
              ) : (
                <CopyCommand
                  label={`${b.name}: ${b.message}`}
                  command={b.command}
                />
              )}
            </li>
          ))}
        </ol>
      ) : null}
      {data.verdict ? (
        <p
          className={
            data.verdict === 'go'
              ? 'text-sm font-medium text-success'
              : 'text-sm font-medium text-destructive'
          }
        >
          {data.verdict === 'go'
            ? t('preflight.verdictGo')
            : t('preflight.verdictNoGo', { count: data.blockers?.length ?? 0 })}
        </p>
      ) : null}
      {data.waiting && !isHeldByRunningWork(data) ? (
        <p className="text-sm text-muted-foreground">
          {t('preflight.waiting')}
        </p>
      ) : data.blocked ? (
        <p className="text-sm text-destructive">{t('preflight.blocked')}</p>
      ) : data.edge ? (
        hideEdgeGuidance ? null : (
          <EdgeUpdateGuidance
            edge={data.edge}
            updateAvailable={data.update_available}
          />
        )
      ) : data.update_available ? (
        <CliFallback>
          {data.install_kind ? (
            <p className="text-xs text-muted-foreground">
              {t(`preflight.local.${data.install_kind}`)}
            </p>
          ) : null}
          <CopyCommand
            label={t(
              data.install_kind
                ? 'preflight.localCommand'
                : 'preflight.upgradeCommand',
            )}
            command={data.upgrade_command}
          />
          {data.rollback_command ? (
            <CopyCommand
              label={t('preflight.rollbackCommand')}
              command={data.rollback_command}
            />
          ) : null}
        </CliFallback>
      ) : null}
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={recheck.isPending}
        onClick={() => recheck.mutate()}
      >
        {recheck.isPending
          ? t('preflight.fix.rechecking')
          : t('preflight.recheckAll')}
      </Button>
    </div>
  )
}
