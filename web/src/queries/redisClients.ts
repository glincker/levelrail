import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { databaseViewerKeys } from './databaseViewer'
import { readSignal } from '../lib/apiRequest'

export interface RedisClient {
  id: string
  addr: string
  age: number
  idle: number
  flags: string
  db: string
  cmd: string
  user: string
}

export interface RedisClients {
  clients: RedisClient[]
  truncated: boolean
}

// Every read is audited because it returns addresses, so this never polls
// or refetches by itself.
export function useRedisClients(name: string) {
  return useQuery({
    queryKey: [...databaseViewerKeys.all(name), 'redis-clients'],
    queryFn: async ({ signal }) => {
      const res = await fetch(
        `/api/v1/databases/${encodeURIComponent(name)}/redis/clients`,
        { signal: readSignal(signal) },
      )
      if (!res.ok) {
        throw new ApiError(res.status, await readErrorMessage(res, 'clients'))
      }
      return (await res.json()) as RedisClients
    },
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
}
