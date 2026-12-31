// Detection and build-settings fetchers for a connected git source:
// POST /api/v1/apps/{name}/git-source/detect and
// PUT /api/v1/apps/{name}/git-source/build (internal/api/git_build_settings.go).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  GitBuildDetection,
  GitSourceAffected,
  GitSourceResource,
  SetGitSourceBuildRequest,
} from '../types/gitSource'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { gitSourceKeys } from './gitSources'

export const gitBuildKeys = {
  detect: (name: string, branch: string) =>
    [...gitSourceKeys.all, 'detect', name, branch] as const,
}

export async function detectGitBuild(
  name: string,
  branch?: string,
  signal?: AbortSignal,
): Promise<GitBuildDetection> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(name)}/git-source/detect`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(branch ? { branch } : {}),
      signal,
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `detect build settings failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as GitBuildDetection
}

export function gitBuildDetectOptions(
  name: string,
  branch: string,
  enabled: boolean,
) {
  return queryOptions({
    queryKey: gitBuildKeys.detect(name, branch),
    queryFn: ({ signal }) => detectGitBuild(name, branch, signal),
    enabled,
    staleTime: 60_000,
    retry: false,
  })
}

// useGitBuildDetection reads the provider's file tree on demand. enabled is
// false until the caller needs it, so a connected card never lists a repo
// that nobody is looking at.
export function useGitBuildDetection(
  name: string,
  branch: string,
  enabled: boolean,
) {
  return useQuery(gitBuildDetectOptions(name, branch, enabled))
}

export async function setGitBuild(
  name: string,
  req: SetGitSourceBuildRequest,
): Promise<GitSourceResource> {
  return apiRequest<GitSourceResource>(
    `/api/v1/apps/${encodeURIComponent(name)}/git-source/build`,
    { method: 'PUT', body: req, fallbackMessage: 'save build settings failed' },
  )
}

export function useSetGitBuild(name: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (req: SetGitSourceBuildRequest) => setGitBuild(name, req),
    onSuccess: (resource) => {
      queryClient.setQueryData(gitSourceKeys.detail(name), resource)
      void queryClient.invalidateQueries({
        queryKey: [...gitSourceKeys.all, 'detect', name],
      })
    },
  })
}

export async function checkGitSourceAffected(
  name: string,
  files: string[],
): Promise<GitSourceAffected> {
  return apiRequest<GitSourceAffected>(
    `/api/v1/apps/${encodeURIComponent(name)}/git-source/affected`,
    {
      method: 'POST',
      body: { files },
      fallbackMessage: 'affected check failed',
    },
  )
}

export function useCheckGitSourceAffected(name: string) {
  return useMutation({
    meta: { errorToast: false },
    mutationFn: (files: string[]) => checkGitSourceAffected(name, files),
  })
}
