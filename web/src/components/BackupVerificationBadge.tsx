import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ShieldAlertGlassIcon, ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Badge, badgeVariants } from '@/components/ui/badge'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  useLatestBackupVerification,
  useVerifyBackup,
} from '../queries/backupVerification'
import type { BackupHistoryRecord } from '../types/backupHistory'
import type { BackupVerificationStatus } from '../types/backupVerification'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'

// One succeeded backup's verification status plus a "Verify" action,
// rendered alongside DownloadBackupLink/RestoreBackupDialog in
// BackupsSection's history table row. Re-downloads the stored object and
// checks it for corruption (checksum, size, a lightweight structural
// check, see internal/backup.VerifyRunner's own doc comment);
// deliberately never a live restore, so this is safe to click at any
// time without risking the database it was taken from.
export function BackupVerificationBadge({
  databaseName,
  backup,
}: {
  databaseName: string
  backup: BackupHistoryRecord
}) {
  const { t } = useTranslation('backups')
  const { data } = useLatestBackupVerification(
    databaseName,
    backup.id,
    backup.status === 'succeeded',
  )
  const verify = useVerifyBackup(databaseName, backup.id)
  const latest = data?.[0]

  function handleVerify() {
    verify.mutate(undefined, {
      onSuccess: () => {
        toast.add({
          title: t('verification.started'),
          description: t('verification.startedDescription'),
          type: 'success',
        })
      },
      onError: (error) => {
        toast.add({
          title: t('verification.failedToStart'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <VerificationBadgeAction
      status={latest?.status}
      error={latest?.error}
      checkedBy={latest?.checked_by}
      disabled={verify.isPending || latest?.status === 'running'}
      onVerify={handleVerify}
    />
  )
}

// Shared between BackupVerificationBadge and VolumeBackupVerificationBadge:
// same badge/status logic and Verify action for both resource kinds, only
// the data source (which hook fetches/mutates) differs between callers.
export function VerificationBadgeAction({
  status,
  error,
  checkedBy,
  disabled,
  onVerify,
}: {
  status?: BackupVerificationStatus
  error?: string
  checkedBy?: string
  disabled: boolean
  onVerify: () => void
}) {
  const { t } = useTranslation('backups')
  return (
    <div className="flex flex-wrap items-center gap-2">
      <VerificationStatusBadge
        status={status}
        error={error}
        checkedBy={checkedBy}
      />
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={disabled}
        onClick={onVerify}
      >
        {t('verification.verify')}
      </Button>
    </div>
  )
}

// Mirrors internal/backup.ScheduledVerificationCheckedBy: the scheduler's
// sentinel value for a verification it ran automatically.
const AUTO_VERIFIED_CHECKED_BY = 'scheduler'

// The error opens on click or Enter, since a title is out of reach of keyboards.
function FailedBadge({
  error,
  children,
}: {
  error?: string
  children: ReactNode
}) {
  const className = 'rounded-full'
  if (!error) {
    return (
      <Badge variant="destructive" className={className}>
        {children}
      </Badge>
    )
  }
  return (
    <Popover>
      <PopoverTrigger
        className={cn(
          badgeVariants({ variant: 'destructive' }),
          className,
          'cursor-pointer focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring',
        )}
      >
        {children}
      </PopoverTrigger>
      <PopoverContent className="max-w-xs text-sm break-words">
        {error}
      </PopoverContent>
    </Popover>
  )
}

function VerificationStatusBadge({
  status,
  error,
  checkedBy,
}: {
  status?: BackupVerificationStatus
  error?: string
  checkedBy?: string
}) {
  const { t } = useTranslation('backups')
  const auto = checkedBy === AUTO_VERIFIED_CHECKED_BY

  if (!status) {
    return (
      <Badge variant="muted" className="rounded-full">
        {t('verification.notVerified')}
      </Badge>
    )
  }
  if (status === 'running') {
    return (
      <Badge variant="muted" className="rounded-full">
        <LevelrailLoader size="inline" decorative />
        {auto ? t('verification.autoVerifying') : t('verification.verifying')}
      </Badge>
    )
  }
  if (status === 'failed') {
    return (
      <FailedBadge error={error}>
        <ShieldAlertGlassIcon
          className="size-4.5 text-tone-warning"
          aria-hidden="true"
        />
        {auto ? t('verification.failedAuto') : t('verification.failed')}
      </FailedBadge>
    )
  }
  return (
    <Badge
      variant="success"
      className="rounded-full"
      title={auto ? t('verification.autoTitle') : undefined}
    >
      <ShieldCheckGlassIcon
        className="size-4.5 text-tone-success"
        aria-hidden="true"
      />
      {auto ? t('verification.autoVerified') : t('verification.verified')}
    </Badge>
  )
}
