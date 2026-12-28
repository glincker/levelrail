import { useQuery } from '@tanstack/react-query'
import type { KafkaView } from '../types/kafkaView'
import { appKeys } from './apps'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '../lib/pollTier'

export const kafkaViewKeys = {
  view: (appName: string) => [...appKeys.detail(appName), 'kafka'] as const,
}

export async function fetchKafkaView(
  appName: string,
  signal?: AbortSignal,
): Promise<KafkaView> {
  return apiRequest<KafkaView>(
    `/api/v1/apps/${encodeURIComponent(appName)}/kafka`,
    { fallbackMessage: 'fetch kafka view failed', signal },
  )
}

// Each refresh runs two Kafka commands in a broker, so it polls slowly.
export function useKafkaView(appName: string) {
  return useQuery({
    queryKey: kafkaViewKeys.view(appName),
    queryFn: ({ signal }) => fetchKafkaView(appName, signal),
    refetchInterval: pollMs('idle'),
    retry: false,
  })
}
