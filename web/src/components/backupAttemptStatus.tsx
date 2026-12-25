import type { VariantProps } from 'class-variance-authority'
import { useTranslation } from 'react-i18next'
import {
  BanGlassIcon,
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  LoaderGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { Badge, type badgeVariants } from '@/components/ui/badge'
import type { BackupStatus } from '../types/backupHistory'
import type { RestoreStatus } from '../types/restoreHistory'
import { SpinIcon } from '@/components/ui/levelrail-loader'

// Shared between BackupsSection's backup and restore history tables: both
// status unions (BackupStatus, RestoreStatus) are the identical four
// literal strings, running/succeeded/failed/canceled, one attempt lifecycle
// reused for two different resources (see store.RestoreHistory's own
// Go-side doc comment for why the backend reuses the same status
// constants rather than defining a second, identically-valued set), so
// one badge/label/icon mapping and one StatusBadge component here covers
// both tables rather than duplicating all three per table.
export type AttemptStatus = BackupStatus | RestoreStatus

const STATUS_LABEL: Record<Exclude<AttemptStatus, 'canceled'>, string> = {
  running: 'Running',
  succeeded: 'Succeeded',
  failed: 'Failed',
}

const STATUS_BADGE_VARIANT: Record<
  AttemptStatus,
  VariantProps<typeof badgeVariants>['variant']
> = {
  running: 'muted',
  succeeded: 'success',
  failed: 'destructive',
  canceled: 'outline',
}

const STATUS_ICON: Record<AttemptStatus, UiIcon> = {
  running: LoaderGlassIcon,
  succeeded: CircleCheckGlassIcon,
  failed: CircleAlertGlassIcon,
  canceled: BanGlassIcon,
}

export function StatusBadge({ status }: { status: AttemptStatus }) {
  const { t } = useTranslation('backups')
  const StatusIcon = STATUS_ICON[status]
  return (
    <Badge variant={STATUS_BADGE_VARIANT[status]} className="rounded-full">
      <SpinIcon
        icon={StatusIcon}
        className={status === 'running' ? 'size-3.5 lr-spin' : 'size-3.5'}
        aria-hidden="true"
      />
      {status === 'canceled' ? t('cancelRun.canceled') : STATUS_LABEL[status]}
    </Badge>
  )
}
