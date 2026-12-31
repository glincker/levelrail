import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PlayGlassIcon, ScrollGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { DatabaseDownloadLink } from '../DatabaseDownloadLink'
import { Card, CardContent } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { RelativeTime, StatusPill, type Tone } from '@/components/kit'
import { formatBytes } from '@/lib/format'
import {
  databaseHealth,
  lastDatabaseChange,
  type HealthState,
} from '@/lib/databaseHealth'
import { engineHasBackups } from '@/lib/databaseCatalog'
import { useAbilities } from '@/hooks/useAbilities'
import {
  useBackupHistory,
  useTriggerBackup,
} from '../../../queries/backupHistory'
import { useStartDatabase } from '../../../queries/databases'
import { useDatabaseSleepActions } from '../../../queries/databaseSleep'
import type { DatabaseResource } from '../../../types/databaseDetail'
import type { ReconcileCondition } from '../../../types/deploy'
import { ConnectDrawer } from '../ConnectDrawer'
import { DatabaseSizeTrend } from '../DatabaseSizeTrend'
import { DatabaseAlertsChip } from '../monitoring/DatabaseAlertsChip'

const TONE_BY_STATE: Record<HealthState, Tone> = {
  healthy: 'success',
  settingUp: 'info',
  asleep: 'neutral',
  stopped: 'neutral',
  attention: 'danger',
  unknown: 'neutral',
}

function Stat({
  label,
  children,
}: {
  label: string
  children: React.ReactNode
}) {
  return (
    <div className="min-w-0 space-y-1">
      <dt className="text-xs text-muted-foreground uppercase">{label}</dt>
      <dd className="text-sm font-medium text-foreground">{children}</dd>
    </div>
  )
}

function SkippedBackupBanner({ database }: { database: DatabaseResource }) {
  const { t } = useTranslation('dbDaily')
  const { can } = useAbilities()
  const backup = useTriggerBackup(database.name)
  const targetId = database.backup_target_id

  return (
    <div
      role="alert"
      className="flex flex-wrap items-center gap-3 rounded-md border border-border bg-muted/30 p-3"
    >
      <div className="min-w-0 flex-1 basis-56 text-sm">
        <p className="font-medium text-foreground">
          {t('skippedBackup.title')}{' '}
          {database.backup_skipped_at ? (
            <RelativeTime at={database.backup_skipped_at} />
          ) : null}
        </p>
        <p className="break-words text-muted-foreground">
          {database.backup_skip_reason}
        </p>
      </div>
      {targetId && can('write:sensitive') ? (
        <Button
          size="sm"
          disabled={backup.isPending}
          onClick={() => {
            backup.mutate(targetId, {
              onSuccess: () => {
                toast.add({
                  title: t('skippedBackup.started'),
                  type: 'success',
                })
              },
              onError: (error) => {
                toast.add({ title: error.message, type: 'error' })
              },
            })
          }}
        >
          {t('skippedBackup.now')}
        </Button>
      ) : null}
    </div>
  )
}

export function StatusHeaderSkeleton() {
  return (
    <Card aria-hidden="true">
      <CardContent className="space-y-4">
        <Skeleton className="h-6 w-32 rounded-full" />
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
          {Array.from({ length: 4 }, (_, i) => (
            <div key={i} className="space-y-1">
              <Skeleton className="h-3 w-16" />
              <Skeleton className="h-4 w-24" />
            </div>
          ))}
        </div>
      </CardContent>
    </Card>
  )
}

export function StatusHeader({
  database,
  conditions,
}: {
  database: DatabaseResource
  conditions: ReconcileCondition[]
}) {
  const { t } = useTranslation('databases')
  const { t: td } = useTranslation('dbDaily')
  const { t: ti } = useTranslation('databaseInsights')
  const health = databaseHealth(database, conditions)
  const hasBackups = engineHasBackups(database.engine)
  const history = useBackupHistory(database.name)
  const start = useStartDatabase()
  const { wake } = useDatabaseSleepActions(database.name)
  const change = lastDatabaseChange(conditions)
  const lastOk = history.data?.find((b) => b.status === 'succeeded')
  const lastFailed = history.data?.[0]?.status === 'failed'
  const sized = ['postgres', 'mysql', 'mariadb'].includes(database.engine)

  function runStart() {
    start.mutate(database.name, {
      onSuccess: () => {
        toast.add({
          title: t('detail.startToast', { name: database.name }),
          type: 'success',
        })
      },
      onError: (error) => {
        toast.add({ title: error.message, type: 'error' })
      },
    })
  }

  function runWake() {
    wake.mutate(undefined, {
      onSuccess: () => {
        toast.add({
          title: t('sleep.wakeToast', { name: database.name }),
          type: 'success',
        })
      },
      onError: (error) => {
        toast.add({ title: error.message, type: 'error' })
      },
    })
  }

  return (
    <Card>
      <CardContent className="space-y-4">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              <StatusPill
                tone={TONE_BY_STATE[health.state]}
                label={t(`status.${health.state}`)}
                live={health.state === 'settingUp'}
              />
              <DatabaseAlertsChip databaseName={database.name} />
            </div>
            <p className="text-sm text-muted-foreground">
              {t(`status.${health.state}Hint`)}
            </p>
            <p className="text-xs break-words text-muted-foreground">
              {change ? (
                <>
                  <span className="font-medium text-foreground">
                    {t('status.lastChange')}
                  </span>{' '}
                  {change.Message || change.Reason}{' '}
                  <RelativeTime at={change.LastTransitionTime} live />
                </>
              ) : (
                t('status.noChange')
              )}
            </p>
          </div>
          {health.action !== 'logs' && !database.provision_state ? (
            <Link
              to="/databases/$name/logs"
              params={{ name: database.name }}
              className={`ml-auto ${buttonVariants({ variant: 'outline', size: 'sm' })}`}
            >
              <ScrollGlassIcon size="1.4em" aria-hidden="true" />
              {td('header.logs')}
            </Link>
          ) : null}
          {database.provision_state ? null : (
            <DatabaseDownloadLink
              databaseName={database.name}
              path="/report?format=markdown"
              label={ti('report.download')}
            />
          )}
          {health.action === 'connect' ? (
            <ConnectDrawer database={database} />
          ) : null}
          {health.action === 'start' ? (
            <Button size="sm" disabled={start.isPending} onClick={runStart}>
              <PlayGlassIcon size="1.4em" aria-hidden="true" />
              {t('detail.start')}
            </Button>
          ) : null}
          {health.action === 'wake' ? (
            <Button size="sm" disabled={wake.isPending} onClick={runWake}>
              <PlayGlassIcon size="1.4em" aria-hidden="true" />
              {wake.isPending ? t('sleep.waking') : t('sleep.wake')}
            </Button>
          ) : null}
          {health.action === 'logs' ? (
            <Link
              to="/databases/$name/logs"
              params={{ name: database.name }}
              className={buttonVariants({ size: 'sm' })}
            >
              <ScrollGlassIcon size="1.4em" aria-hidden="true" />
              {t('status.viewLogs')}
            </Link>
          ) : null}
        </div>
        {database.backup_skip_reason ? (
          <SkippedBackupBanner database={database} />
        ) : null}
        <dl className="grid grid-cols-2 gap-4 sm:grid-cols-4">
          <Stat label={t('connection.engine')}>
            <span className="capitalize">{database.engine}</span>{' '}
            <span className="font-mono text-muted-foreground">
              {database.version}
            </span>
          </Stat>
          {sized && !database.provision_state ? (
            <Stat label={td('header.dataSize')}>
              <DatabaseSizeTrend database={database} />
            </Stat>
          ) : null}
          {hasBackups ? (
            <>
              <Stat label={t('status.lastBackup')}>
                {history.isPending ? (
                  <Skeleton className="h-4 w-20" />
                ) : lastOk?.finished_at ? (
                  <RelativeTime at={lastOk.finished_at} />
                ) : (
                  <span className="text-muted-foreground">
                    {t('status.noBackupYet')}
                  </span>
                )}
                {lastFailed ? (
                  <Link
                    to="/databases/$name/overview"
                    params={{ name: database.name }}
                    hash="backups"
                    className="block text-xs text-destructive hover:underline"
                  >
                    {td('header.lastFailed')}. {td('header.openBackups')}
                  </Link>
                ) : null}
              </Stat>
              <Stat label={t('status.backupSize')}>
                {lastOk?.size_bytes ? (
                  formatBytes(lastOk.size_bytes)
                ) : (
                  <span className="text-muted-foreground">
                    {t('status.none')}
                  </span>
                )}
              </Stat>
              <Stat label={t('status.schedule')}>
                {database.backup_schedule ? (
                  <>
                    <span className="font-mono">
                      {database.backup_schedule}
                    </span>
                    {database.backup_paused ? (
                      <span className="block text-xs text-muted-foreground">
                        {t('list.backupsPaused')}
                      </span>
                    ) : null}
                  </>
                ) : (
                  <span className="text-muted-foreground">
                    {t('status.notScheduled')}
                  </span>
                )}
              </Stat>
            </>
          ) : null}
        </dl>
      </CardContent>
    </Card>
  )
}
