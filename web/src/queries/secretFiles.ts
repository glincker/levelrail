// Which secret variables of an app arrive as files. Names only, never values:
// GET /api/v1/apps/{name}/secret-files and PUT .../secrets/{key}/delivery.

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface SecretFiles {
  keys: string[]
  mount_dir: string
}

export const secretFileKeys = {
  list: (appName: string) => ['secret-files', appName] as const,
}

export function useSecretFiles(appName: string) {
  return useQuery({
    queryKey: secretFileKeys.list(appName),
    queryFn: ({ signal }) =>
      apiRequest<SecretFiles>(
        `/api/v1/apps/${encodeURIComponent(appName)}/secret-files`,
        { signal, fallbackMessage: 'list secret files failed' },
      ),
  })
}

export function useSetSecretDelivery(appName: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: ({ key, file }: { key: string; file: boolean }) =>
      apiRequest<void>(
        `/api/v1/apps/${encodeURIComponent(appName)}/secrets/${encodeURIComponent(key)}/delivery`,
        {
          method: 'PUT',
          body: { file },
          fallbackMessage: 'set secret delivery failed',
        },
      ),
    // Awaited, so the control stays disabled until the list is current.
    invalidate: [secretFileKeys.list(appName)],
  })
}

// ref: a8aef6f6a9a0
