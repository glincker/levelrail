import { useQuery } from '@tanstack/react-query'
import { useBuildPlacement } from '../../queries/buildRunners'
import { fixesQueryOptions } from '../../queries/fixit'

export const SWAP_FIX_ID = 'host.swap.create'

/** True when the swap fix can be applied here and builds run only on this server. */
export function useSwapAvailable(enabled: boolean): boolean {
  const fixes = useQuery({ ...fixesQueryOptions(), enabled })
  const placement = useBuildPlacement(enabled)
  if (!enabled || !placement.data) return false
  const local = (placement.data.nodes ?? []).every(
    (n) => n.kind === 'control_plane',
  )
  return (
    local &&
    Boolean(
      fixes.data?.some(
        (f) => f.id === SWAP_FIX_ID && f.failing && f.kind === 'auto',
      ),
    )
  )
}

// ref: 744e5b11db8f
