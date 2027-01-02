import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { useStartBackupDrills } from '../../../queries/restoreDrillBatch'
import type { BackupCoverage } from '../../../types/backupCoverage'
import { rowLabel } from '../coverageHelpers'
import {
  DatabaseBackupNow,
  ProtectButton,
  VolumeBackupNow,
} from '../CoverageRowActions'
import { useDrillRefusedTargetIds } from '../drillRefusal'
import {
  MAX_NEXT_ACTIONS,
  nextActionKey,
  nextActions,
  type NextAction,
} from './todayModel'

function TestButton({ backupIds }: { backupIds: string[] }) {
  const { t } = useTranslation(['backupsToday', 'backups'])
  const start = useStartBackupDrills()
  const { can } = useAbilities()
  if (!can('write:sensitive')) return null
  return (
    <Button
      type="button"
      size="sm"
      disabled={start.isPending}
      onClick={() => {
        start.mutate(backupIds, {
          onSuccess: (r) => {
            toast.add(
              r.error === undefined
                ? {
                    title: t('next.testStarted', { count: r.started }),
                    description: t('backups:health.drillStartedDescription'),
                    type: 'success',
                  }
                : {
                    title: t('next.testPartial', {
                      started: r.started,
                      total: r.total,
                    }),
                    description: r.error,
                    type: 'error',
                  },
            )
          },
        })
      }}
    >
      {t('next.testNow')}
    </Button>
  )
}

function ActionControl({
  action,
  data,
  onNeedTarget,
  onSettings,
}: {
  action: NextAction
  data: BackupCoverage
  onNeedTarget: () => void
  onSettings: () => void
}) {
  const { t } = useTranslation('backupsToday')
  switch (action.kind) {
    case 'protect':
      return (
        <ProtectButton
          row={action.row}
          targets={data.targets}
          onNeedTarget={onNeedTarget}
        />
      )
    case 'failing':
    case 'backupNow':
      return action.row.kind === 'volume' ? (
        <VolumeBackupNow row={action.row} />
      ) : (
        <DatabaseBackupNow row={action.row} />
      )
    case 'test':
      return <TestButton backupIds={action.backupIds} />
    case 'sameDisk':
      return (
        <Button
          size="sm"
          nativeButton={false}
          render={<Link to="/settings/backup-targets" />}
        >
          {t('next.addDestination')}
        </Button>
      )
    default:
      return (
        <Button type="button" size="sm" onClick={onSettings}>
          {t('next.openSettings')}
        </Button>
      )
  }
}

/** NextActions lists the few jobs worth doing today, most urgent first. */
export function NextActions({
  data,
  onNeedTarget,
  onSettings,
}: {
  data: BackupCoverage
  onNeedTarget: () => void
  onSettings: () => void
}) {
  const { t } = useTranslation(['backupsToday', 'backups'])
  const refused = useDrillRefusedTargetIds()
  const all = nextActions(data, refused)
  const shown = all.slice(0, MAX_NEXT_ACTIONS)
  const more = all.length - shown.length
  return (
    <section
      aria-labelledby="next-actions-title"
      className="rounded-lg border border-border"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-3 py-1.5">
        <h2 id="next-actions-title" className="py-0.5 text-sm font-semibold">
          {t('next.title')}
        </h2>
        {all.some((a) => a.kind === 'protect') ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={onNeedTarget}
          >
            {t('backups:summary.protectEverything')}
          </Button>
        ) : null}
      </div>
      {all.length === 0 ? (
        <p className="px-3 py-3 text-sm text-muted-foreground">
          {t('next.none')}
        </p>
      ) : (
        <ol>
          {shown.map((action) => (
            <li
              key={nextActionKey(action)}
              className="flex items-center gap-3 border-b border-border px-3 py-2 last:border-b-0"
            >
              <p className="min-w-0 flex-1 text-sm">
                {'row' in action
                  ? t(`next.${action.kind}`, { name: rowLabel(action.row) })
                  : action.kind === 'test'
                    ? t('next.test', { count: action.backupIds.length })
                    : t(`next.${action.kind}`)}
              </p>
              <ActionControl
                action={action}
                data={data}
                onNeedTarget={onNeedTarget}
                onSettings={onSettings}
              />
            </li>
          ))}
        </ol>
      )}
      {more > 0 ? (
        <p className="border-t border-border px-3 py-1.5 text-xs text-muted-foreground">
          {t('next.more', { count: more })}
        </p>
      ) : null}
    </section>
  )
}

// ref: c5a36c78abc5
