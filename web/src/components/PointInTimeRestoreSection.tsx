import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { InfoGlassIcon } from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { formatDate } from '../lib/format'
import { PITRBinlogCopy } from './PITRBinlogCopy'
import { BaseBackupScheduleField } from './BaseBackupScheduleField'
import { WalShipStatusItem } from './WalShipStatusItem'
import { RecoveryTimeline } from './databases/RecoveryTimeline'
import {
  BaseBackupHistoryTableView,
  PITRRestoreHistoryTableView,
} from './PITRHistoryTables'
import { HistoryLoadError } from './RestoreHistoryTable'
import { TriggerBackupRowView } from './BackupsSection'
import {
  useBaseBackupHistory,
  useDisablePITR,
  useEnablePITR,
  usePITRRestoreHistory,
  usePITRStatus,
  useTriggerBaseBackup,
} from '../queries/pitr'
import type { DatabaseResource } from '../types/databaseDetail'

// MySQL and MariaDB restore into a new database, so their dialog is a separate chunk.
const PITRRestoreIntoNewDialog = lazy(() =>
  import('./PITRRestoreIntoNewDialog').then((m) => ({
    default: m.PITRRestoreIntoNewDialog,
  })),
)

const PITRPostgresRestoreDialog = lazy(() =>
  import('./PITRPostgresRestoreDialog').then((m) => ({
    default: m.PITRPostgresRestoreDialog,
  })),
)

const PITR_ENGINES = new Set(['postgres', 'mysql', 'mariadb'])
const NEW_DATABASE_ENGINES = new Set(['mysql', 'mariadb'])

// Point-in-time restore (internal/api/pitr.go) for Postgres (WAL archiving,
// restores in place) and MySQL or MariaDB (binlog archiving, restores into
// a new database): a
// separate card from BackupsSection rather than folded into it, since
// the two restore modes have genuinely different inputs (a specific past
// backup vs. an arbitrary timestamp within a continuously recoverable
// window) and BackupsSection is already near this codebase's own
// 500-line file budget.
//
// IMPORTANT CAVEAT, surfaced directly in this card whenever PITR isn't
// enabled yet: point-in-time restore only ever covers the time range
// from when it was turned on, forward. Nothing before that moment is
// recoverable by timestamp, only by an ordinary backup if one happened
// to exist from that period (BackupsSection's own restore flow).
export function PointInTimeRestoreSection({
  database,
  restoreAt,
}: {
  database: DatabaseResource
  restoreAt?: string
}) {
  if (!PITR_ENGINES.has(database.engine)) {
    return null
  }
  return (
    <PointInTimeRestoreCard
      databaseName={database.name}
      engine={database.engine}
      restoreAt={restoreAt}
    />
  )
}

function PointInTimeRestoreCard({
  databaseName,
  engine,
  restoreAt,
}: {
  databaseName: string
  engine: string
  restoreAt?: string
}) {
  const status = usePITRStatus(databaseName)
  const { t } = useTranslation('databases')
  const { t: tv } = useTranslation('restoreVerification')
  const enablePITR = useEnablePITR(databaseName)
  const disablePITR = useDisablePITR(databaseName)
  const card = useRef<HTMLDivElement>(null)

  // The card loads lazily, after the router has already tried the hash.
  useEffect(() => {
    if (window.location.hash === '#point-in-time')
      card.current?.scrollIntoView?.({ block: 'start' })
  }, [])

  return (
    <Card ref={card} id="point-in-time" className="scroll-mt-20">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between">
        <CardTitle>{t('pitrSection.title')}</CardTitle>
        {status.data?.enabled ? (
          <ConfirmAction
            trigger={(open) => (
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={disablePITR.isPending}
                onClick={open}
              >
                {disablePITR.isPending
                  ? t('pitrSection.disabling')
                  : t('pitrSection.disable')}
              </Button>
            )}
            title={t('pitrDisable.title', { name: databaseName })}
            consequences={[t('pitrDisable.stops'), t('pitrDisable.keeps')]}
            confirmLabel={t('pitrDisable.confirm')}
            pending={disablePITR.isPending}
            onConfirm={(close) => {
              disablePITR.mutate(undefined, {
                onSuccess: () => {
                  toast.add({
                    title: t('pitrSection.disabled'),
                    description: t('pitrSection.kept'),
                    type: 'success',
                  })
                  close()
                },
              })
            }}
          />
        ) : null}
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {status.isLoading ? <Skeleton className="h-16 w-full" /> : null}

        {/* An unread status is unknown, so it must not offer Enable. */}
        {status.isError && !status.data ? (
          <div className="flex flex-col items-start gap-2">
            <HistoryLoadError what="status" error={status.error} />
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                void status.refetch()
              }}
            >
              {tv('load.retry')}
            </Button>
          </div>
        ) : null}

        {status.data && !status.data.enabled ? (
          <div className="flex flex-col gap-3">
            <p className="text-sm text-muted-foreground">
              {NEW_DATABASE_ENGINES.has(engine) ? (
                <PITRBinlogCopy />
              ) : (
                t('pitrSection.intro')
              )}
            </p>
            <p className="flex items-start gap-1.5 text-xs text-muted-foreground">
              <InfoGlassIcon
                className="mt-0.5 size-5 shrink-0 text-tone-info"
                aria-hidden="true"
              />
              {t('pitrSection.forwardOnly')}
            </p>
            {enablePITR.isError ? (
              <p className="text-sm text-destructive">
                {enablePITR.error.message}
              </p>
            ) : null}
            <div>
              <Button
                type="button"
                disabled={enablePITR.isPending}
                onClick={() => {
                  enablePITR.mutate(undefined, {
                    onSuccess: () => {
                      toast.add({
                        title: t('pitrSection.enabled'),
                        description: t('pitrSection.takeBase'),
                        type: 'success',
                      })
                    },
                  })
                }}
              >
                {enablePITR.isPending
                  ? t('pitrSection.enabling')
                  : t('pitrSection.enable')}
              </Button>
            </div>
          </div>
        ) : null}

        {status.data?.enabled ? (
          <EnabledPITRContent
            databaseName={databaseName}
            engine={engine}
            restoreAt={restoreAt}
          />
        ) : null}
      </CardContent>
    </Card>
  )
}

function EnabledPITRContent({
  databaseName,
  engine,
  restoreAt,
}: {
  databaseName: string
  engine: string
  restoreAt?: string
}) {
  const status = usePITRStatus(databaseName)
  const baseBackups = useBaseBackupHistory(databaseName)
  const triggerBaseBackup = useTriggerBaseBackup(databaseName)
  const restoreHistory = usePITRRestoreHistory(databaseName)

  const { t } = useTranslation('databases')
  const pitrWindow = status.data
  // Each pick remounts the dialog, which reads the time when it opens.
  const [picked, setPicked] = useState<{ at: string; n: number } | null>(null)
  const dialogTime = picked?.at ?? restoreAt
  // An empty list means no restore mode exists; absent means an older server.
  const restoreUnavailable = pitrWindow?.restore_modes?.length === 0
  const succeededBackups = (baseBackups.data ?? []).filter(
    (b) => b.status === 'succeeded',
  )

  return (
    <div className="flex flex-col gap-5">
      <dl className="grid grid-cols-2 gap-4 sm:grid-cols-3">
        <div>
          <dt className="text-xs text-muted-foreground uppercase">
            {t('pitrSection.since')}
          </dt>
          <dd className="mt-1 text-sm text-foreground">
            {formatDate(pitrWindow?.enabled_at, t('pitrSection.unknown'))}
          </dd>
        </div>
        <div>
          <dt className="text-xs text-muted-foreground uppercase">
            {t('pitrSection.window')}
          </dt>
          <dd className="mt-1 text-sm text-foreground">
            {pitrWindow?.window_error ? (
              <span className="text-destructive">
                {pitrWindow.window_error}
              </span>
            ) : pitrWindow?.has_base_backup && pitrWindow.window_start ? (
              <>
                {formatDate(pitrWindow.window_start, '-')} &ndash;{' '}
                {formatDate(pitrWindow.window_end, '-')}
              </>
            ) : (
              <span className="text-muted-foreground italic">
                {t('pitrSection.noBase')}
              </span>
            )}
          </dd>
        </div>
        <WalShipStatusItem ship={pitrWindow?.wal_ship} />
      </dl>

      {pitrWindow ? (
        <RecoveryTimeline
          status={pitrWindow}
          backups={baseBackups.data ?? []}
          onPick={
            restoreUnavailable
              ? undefined
              : (at) => setPicked((p) => ({ at, n: (p?.n ?? 0) + 1 }))
          }
        />
      ) : null}

      <BaseBackupScheduleField
        key={pitrWindow?.base_backup_schedule ?? ''}
        databaseName={databaseName}
        schedule={pitrWindow?.base_backup_schedule ?? ''}
        targetId={pitrWindow?.base_backup_target_id ?? ''}
      />

      <div className="flex flex-col gap-2">
        <h3 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
          {t('pitrSection.baseBackups')}
        </h3>
        <TriggerBackupRowView
          pickerId="base-backup-target-picker"
          trigger={triggerBaseBackup}
        />
        <BaseBackupHistoryTableView
          history={baseBackups.data ?? []}
          isLoading={baseBackups.isLoading}
          error={baseBackups.error}
        />
      </div>

      <div className="flex flex-col gap-2">
        <div className="flex items-center justify-between">
          <h3 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
            {t('pitrSection.restoreHeading')}
          </h3>
          {restoreUnavailable ? (
            <Button type="button" variant="outline" size="sm" disabled>
              {t('pitrUnavailable.button')}
            </Button>
          ) : NEW_DATABASE_ENGINES.has(engine) ? (
            <Suspense fallback={null}>
              <PITRRestoreIntoNewDialog
                key={picked?.n ?? 0}
                restoreAt={dialogTime}
                databaseName={databaseName}
                engine={engine}
                pitrWindow={pitrWindow}
                succeededBackups={succeededBackups}
              />
            </Suspense>
          ) : (
            <Suspense fallback={null}>
              <PITRPostgresRestoreDialog
                key={picked?.n ?? 0}
                databaseName={databaseName}
                restoreAt={dialogTime}
                pitrWindow={pitrWindow}
                succeededBackups={succeededBackups}
              />
            </Suspense>
          )}
        </div>
        {restoreUnavailable ? (
          <p className="text-sm text-muted-foreground">
            {t('pitrUnavailable.reason')}
          </p>
        ) : null}
        <PITRRestoreHistoryTableView
          history={restoreHistory.data ?? []}
          isLoading={restoreHistory.isLoading}
          error={restoreHistory.error}
        />
      </div>
    </div>
  )
}
