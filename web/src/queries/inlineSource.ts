// POST /api/v1/apps/{name}/builds with inline_source: build and deploy from
// a pasted Dockerfile and optional context files, no git repo involved.

import { useMutation, useQueryClient } from '@tanstack/react-query'
import { deployKeys } from './deploys'
import { deployAttemptKeys } from './deployAttempts'
import { apiRequest } from '../lib/apiRequest'

export interface InlineContextFile {
  path: string
  content: string
}

export interface InlineDockerfileInput {
  dockerfile: string
  files: InlineContextFile[]
}

export interface InlineDockerfileResult {
  id?: string
}

export async function deployInlineDockerfile(
  appName: string,
  input: InlineDockerfileInput,
): Promise<InlineDockerfileResult> {
  return apiRequest<InlineDockerfileResult>(
    `/api/v1/apps/${encodeURIComponent(appName)}/builds`,
    {
      method: 'POST',
      body: {
        build: { type: 'dockerfile' },
        inline_source: { dockerfile: input.dockerfile, files: input.files },
      },
      fallbackMessage: 'inline build failed',
    },
  )
}

export function useDeployInlineDockerfile(appName: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (input: InlineDockerfileInput) =>
      deployInlineDockerfile(appName, input),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: deployKeys.status(appName),
      })
      void queryClient.invalidateQueries({
        queryKey: deployAttemptKeys.list(appName),
      })
    },
  })
}
