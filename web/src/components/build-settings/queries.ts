import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../../lib/apiRequest'
import type { BuildSettings, BuildSettingsPayload } from './buildSettingsForm'

const key = (name: string) => ['build-settings', name] as const

function url(name: string) {
  return `/api/v1/apps/${encodeURIComponent(name)}/build-settings`
}

export function useBuildSettings(name: string) {
  return useQuery({
    queryKey: key(name),
    queryFn: ({ signal }) =>
      apiRequest<BuildSettings>(url(name), {
        signal,
        fallbackMessage: 'could not load build settings',
      }),
  })
}

export function useSaveBuildSettings(name: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: BuildSettingsPayload) =>
      apiRequest<BuildSettings>(url(name), {
        method: 'PUT',
        body,
        fallbackMessage: 'could not save build settings',
      }),
    onSuccess: (data) => {
      qc.setQueryData(key(name), data)
      void qc.invalidateQueries({ queryKey: ['git-sources'] })
    },
  })
}
