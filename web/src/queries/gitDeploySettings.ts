// PUT /api/v1/apps/{name}/git-source/deploy-settings
// (internal/api/git_deploy_settings.go): push path filters and forge status
// reporting for an app's connected git source.

import { useMutation, useQueryClient } from '@tanstack/react-query'
import type {
  GitDeploySettings,
  GitSourceResource,
  SetGitDeploySettingsRequest,
} from '../types/gitSource'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { gitSourceKeys } from './gitSources'

export async function setGitDeploySettings(
  name: string,
  req: SetGitDeploySettingsRequest,
): Promise<GitDeploySettings> {
  return apiRequest<GitDeploySettings>(
    `/api/v1/apps/${encodeURIComponent(name)}/git-source/deploy-settings`,
    {
      method: 'PUT',
      body: req,
      fallbackMessage: 'save deploy settings failed',
    },
  )
}

export function useSetGitDeploySettings(name: string) {
  const queryClient = useQueryClient()
  return useMutation<GitDeploySettings, ApiError, SetGitDeploySettingsRequest>({
    mutationFn: (req) => setGitDeploySettings(name, req),
    onSuccess: (settings, req) => {
      queryClient.setQueryData<GitSourceResource>(
        gitSourceKeys.detail(name),
        (prev) =>
          prev
            ? {
                ...prev,
                ...settings,
                ...(req.trigger_mode ? { trigger_mode: req.trigger_mode } : {}),
              }
            : prev,
      )
    },
  })
}
