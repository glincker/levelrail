import { useQuery } from '@tanstack/react-query'
import type { KafkaView } from '../types/kafkaView'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'

export const kafkaViewKeys = {
  view: (appName: string) => [...appKeys.detail(appName), 'kafka'] as const,
}

export async function fetchKafkaView(appName: string): Promise<KafkaView> {
  const res = await fetch(`/api/v1/apps/${encodeURIComponent(appName)}/kafka`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch kafka view failed: ${res.status}`),
    )
  }
  return (await res.json()) as KafkaView
}

// Each refresh runs two Kafka commands in a broker, so it polls slowly.
export function useKafkaView(appName: string) {
  return useQuery({
    queryKey: kafkaViewKeys.view(appName),
    queryFn: () => fetchKafkaView(appName),
    refetchInterval: pollMs('idle'),
    retry: false,
  })
}
