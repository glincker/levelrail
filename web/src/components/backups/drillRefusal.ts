import { useQuery } from '@tanstack/react-query'
import { backupTargetListQueryOptions } from '../../queries/backupTargets'
import type { BackupTarget } from '../../types/backupTarget'

// Mirrors the server: drills cannot read back local or node directory targets.
export function isDrillRefused(
  target: Pick<BackupTarget, 'provider' | 'endpoint'>,
): boolean {
  const endpoint = target.endpoint ?? ''
  return (
    target.provider === 'local' ||
    endpoint.startsWith('local://') ||
    endpoint.startsWith('agent://')
  )
}

export function useDrillRefusedTargetIds(): ReadonlySet<string> {
  const { data } = useQuery({ ...backupTargetListQueryOptions(), retry: false })
  return new Set((data ?? []).filter(isDrillRefused).map((x) => x.id))
}

// ref: 33b346dc0648
