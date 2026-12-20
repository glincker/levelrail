import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useBackupReadiness } from '../../queries/backupReadiness'
import { useControlPlaneDr } from '../../queries/controlPlaneDr'
import { useRehydrateReport } from '../../queries/rehydrate'
import { useResilienceReport } from '../../queries/resilience'
import { useBackupTargetsOptional } from '../../queries/backupTargets'
import { ProtectPlanDialog } from '../backups/ProtectPlanDialog'
import { userListQueryOptions } from '../../queries/users'
import { deriveRecovery, type RecoverySource } from './recoveryVerdict'

/** RecoveryChip is the attention rail form of the recovery verdict: only gaps or nothing backed up show. */
export function RecoveryChip() {
  const { t } = useTranslation('recovery')
  const isRoot = useIsRoot()
  const users = useQuery(userListQueryOptions())
  const readiness = useBackupReadiness()
  const dr = useControlPlaneDr()
  const resilience = useResilienceReport()
  const rehydrate = useRehydrateReport(isRoot)
  const targets = useBackupTargetsOptional()
  const [fixing, setFixing] = useState(false)

  if (
    users.isPending ||
    readiness.isPending ||
    dr.isPending ||
    resilience.isPending ||
    (isRoot && rehydrate.isPending)
  ) {
    return null
  }
  // A failed refetch keeps old data, so errored sources are dropped like the full card does.
  const unchecked: RecoverySource[] = []
  if (users.isError) unchecked.push('access')
  if (readiness.isError) unchecked.push('readiness')
  if (dr.isError) unchecked.push('dr')
  if (resilience.isError) unchecked.push('resilience')
  if (isRoot && rehydrate.isError) unchecked.push('rehydrate')
  const { state, gaps } = deriveRecovery({
    readiness: readiness.isError ? undefined : readiness.data,
    dr: dr.isError ? undefined : dr.data,
    resilience: resilience.isError ? undefined : resilience.data,
    rehydrate: isRoot && !rehydrate.isError ? rehydrate.data : null,
    unchecked,
  })
  if (state !== 'gaps' && state !== 'not_setup') return null
  const total = readiness.data?.summary.total ?? 0
  // Nothing to protect yet is not a gap worth a warning.
  if (state === 'not_setup' && total === 0) return null
  const text =
    state === 'gaps'
      ? t('gapsShort', { count: gaps.length })
      : t('summary.not_setup')
  // Same rule as the full card: a plan needs a target, so without one go add it.
  const canFix = state === 'gaps' && gaps.length > 0
  const noTarget = targets.data?.length === 0
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1 rounded-full border py-0.5 pr-1 pl-2.5 text-xs font-medium',
        TONE.warning.soft,
        TONE.warning.border,
        TONE.warning.text,
      )}
    >
      <Link
        to="/backups"
        className="inline-flex items-center gap-1.5 hover:underline max-sm:-my-1.5 max-sm:min-h-8"
      >
        <ShieldCheckGlassIcon aria-hidden="true" className="size-4.5" />
        <span>{t('title')}</span>
        <span className="font-normal">{text}</span>
      </Link>
      {canFix && noTarget ? (
        <Link
          to="/settings/backup-targets"
          className="rounded-full px-1.5 py-0.5 underline-offset-2 hover:underline"
        >
          {t('action.addTarget')}
        </Link>
      ) : canFix ? (
        <Button
          size="xs"
          variant="ghost"
          onClick={() => {
            setFixing(true)
          }}
        >
          {t('action.fix')}
        </Button>
      ) : null}
      {fixing ? (
        <ProtectPlanDialog
          onClose={() => {
            setFixing(false)
          }}
        />
      ) : null}
    </span>
  )
}

// ref: a80b7473bb97
