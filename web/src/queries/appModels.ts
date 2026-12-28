// Fetchers and mutation hooks for /api/v1/apps/{name}/models
// (internal/api/apps_models.go).

import { useQuery } from '@tanstack/react-query'
import { requestJson, requestVoid } from './models'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface AppModel {
  model: string
  model_ref: string
  base_url: string
  key_id: string
  env_prefix: string
  env_vars: string[]
  created_at: string
}

export const appModelKeys = {
  list: (appName: string) => ['appModels', appName] as const,
}

const appModelsUrl = (appName: string) =>
  `/api/v1/apps/${encodeURIComponent(appName)}/models`

export function useAppModels(appName: string) {
  return useQuery({
    queryKey: appModelKeys.list(appName),
    queryFn: ({ signal }) =>
      requestJson<AppModel[]>(
        appModelsUrl(appName),
        { signal: readSignal(signal) },
        'fetch app models',
      ),
    enabled: appName.length > 0,
  })
}

export function useAttachAppModel(appName: string) {
  return useApiMutation({
    fn: (input: { model: string; envPrefix?: string }) =>
      requestJson<AppModel>(
        appModelsUrl(appName),
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            model: input.model,
            env_prefix: input.envPrefix,
          }),
        },
        'attach model',
      ),
    invalidate: [appModelKeys.list(appName)],
  })
}

export function useDetachAppModel(appName: string) {
  return useApiMutation({
    fn: (model: string) =>
      requestVoid(
        `${appModelsUrl(appName)}/${encodeURIComponent(model)}`,
        { method: 'DELETE' },
        'detach model',
      ),
    invalidate: [appModelKeys.list(appName)],
  })
}

// ref: b496bbd7e445
