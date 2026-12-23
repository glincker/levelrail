import { useQuery } from '@tanstack/react-query'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useBackupReadiness } from '../../queries/backupReadiness'
import { useControlPlaneDr } from '../../queries/controlPlaneDr'
import { useRehydrateReport } from '../../queries/rehydrate'
import { useResilienceReport } from '../../queries/resilience'
import { userListQueryOptions } from '../../queries/users'
import { deriveRecovery, type RecoverySource } from './recoveryVerdict'

/** The recovery verdict when it is worth a warning: real gaps, or data with no backup at all. */
export function useRecoveryWarning(): {
  state: 'gaps' | 'not_setup'
  gaps: number
} | null {
  const isRoot = useIsRoot()
  const users = useQuery(userListQueryOptions())
  const readiness = useBackupReadiness()
  const dr = useControlPlaneDr()
  const resilience = useResilienceReport()
  const rehydrate = useRehydrateReport(isRoot)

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
  // Nothing to protect yet is not a gap worth a warning.
  if (state === 'not_setup' && (readiness.data?.summary.total ?? 0) === 0)
    return null
  return { state, gaps: gaps.length }
}

// ref: cbd541f72b9e
