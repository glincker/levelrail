// Build only repositories (internal/api/ci_repos.go): pipelines without a hosted app.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { connectGitSource } from '../lib/gitSourceConnect'
import type { FormState } from '../lib/gitSourceForm'
import type { CIRepo } from '../types/ciRepos'
import type { PipelineRun, PipelineSyncResult } from '../types/pipelines'
import { appKeys } from './apps'
import { jsonInit, pipelineKeys, requestJson } from './pipelines'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

const REPOS_URL = '/api/v1/ci/repos'

export const ciRepoKeys = {
  all: ['ci-repos'] as const,
}

function repoUrl(name: string): string {
  return `${REPOS_URL}/${encodeURIComponent(name)}`
}

export function useCIRepos() {
  return useQuery({
    queryKey: ciRepoKeys.all,
    queryFn: ({ signal }) =>
      requestJson<CIRepo[]>(REPOS_URL, 'fetch build only repositories', {
        signal: readSignal(signal),
      }),
  })
}

export function useLastPipelineRun(app: string) {
  return useQuery({
    queryKey: [...pipelineKeys.all(app), 'last-run'] as const,
    queryFn: async ({ signal }) => {
      const runs = await requestJson<PipelineRun[]>(
        `/api/v1/apps/${encodeURIComponent(app)}/pipeline-runs?limit=1`,
        'fetch last pipeline run',
        { signal: readSignal(signal) },
      )
      return runs[0] ?? null
    },
  })
}

export function useAddCIRepo() {
  const qc = useQueryClient()
  return useApiMutation({
    meta: { errorToast: false },
    invalidate: [ciRepoKeys.all],
    // A failed cleanup can leave the entry behind, so the list is read again.
    onError: () => void qc.invalidateQueries({ queryKey: ciRepoKeys.all }),
    fn: async ({ name, form }: { name: string; form: FormState }) => {
      await requestJson<CIRepo>(
        REPOS_URL,
        'add repository',
        jsonInit('POST', { name }),
      )
      let connected
      try {
        connected = await connectGitSource(name, form)
      } catch (err) {
        // A half connected entry would block the name on the next try.
        await requestJson<unknown>(repoUrl(name), 'remove repository', {
          method: 'DELETE',
        }).catch(() => undefined)
        throw err
      }
      const found = await requestJson<PipelineSyncResult>(
        `/api/v1/apps/${encodeURIComponent(name)}/pipeline-sync`,
        'sync pipelines',
        { method: 'POST' },
      ).then(
        (sync) => sync.items.length,
        () => null,
      )
      return { ...connected, found }
    },
  })
}

export function useRemoveCIRepo() {
  return useApiMutation({
    meta: { errorToast: false },
    invalidate: [ciRepoKeys.all],
    fn: (name: string) =>
      requestJson<unknown>(repoUrl(name), 'remove repository', {
        method: 'DELETE',
      }),
  })
}

export function useConvertCIRepo() {
  return useApiMutation({
    meta: { errorToast: false },
    invalidate: [ciRepoKeys.all, appKeys.all],
    fn: ({ name, port }: { name: string; port: number }) =>
      requestJson<CIRepo>(
        `${repoUrl(name)}/convert`,
        'convert repository',
        jsonInit('POST', { port }),
      ),
  })
}

// ref: edf227fb1c22
