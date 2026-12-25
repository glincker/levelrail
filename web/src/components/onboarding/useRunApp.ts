import { useQuery } from '@tanstack/react-query'
import { appListQueryOptions } from '../../queries/apps'

/** useRunApp says whether the app this run deployed answers yet; AppLive and the tray keep the shared list fresh. */
export function useRunApp(name: string | undefined): { live: boolean } {
  const { data } = useQuery({
    ...appListQueryOptions(),
    enabled: name !== undefined,
  })
  return {
    live: data?.find((a) => a.name === name)?.status.variant === 'success',
  }
}

// ref: 8174ebb83ada
