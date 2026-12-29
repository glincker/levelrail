// GET /api/v1/settings/ai-assistant: the active model, fallback chain and
// limits for the AI assistant. Provider keys never round-trip; `configured`
// says whether a usable provider chain exists.

import { queryOptions, useQuery, useSuspenseQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export const aiAssistantSettingsKeys = {
  all: ['ai-assistant-settings'] as const,
}

export interface AiSelection {
  provider: string
  model: string
}

export interface AiAssistantConfig {
  configured: boolean
  active?: AiSelection
  fallback: AiSelection[]
  limits: { max_steps: number; monthly_token_budget?: number }
  token_usage_month?: number
}

export async function fetchAiAssistantSettings(
  signal?: AbortSignal,
): Promise<AiAssistantConfig> {
  return apiRequest<AiAssistantConfig>('/api/v1/settings/ai-assistant', {
    fallbackMessage: 'fetch AI assistant settings failed',
    signal,
  })
}

export function aiAssistantSettingsQueryOptions() {
  return queryOptions({
    queryKey: aiAssistantSettingsKeys.all,
    queryFn: ({ signal }) => fetchAiAssistantSettings(signal),
    staleTime: 60_000,
  })
}

export function useAiAssistantSettings() {
  return useSuspenseQuery(aiAssistantSettingsQueryOptions())
}

export function useAiConfig() {
  return useQuery(aiAssistantSettingsQueryOptions())
}
