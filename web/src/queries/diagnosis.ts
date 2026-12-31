// Query-key factory and fetcher for GET /api/v1/apps/{name}/diagnose
// (internal/api/diagnose.go's handleDiagnoseApp). Unlike
// queries/deploys.ts and queries/deployAttempts.ts, this is fetched
// lazily (plain useQuery with `enabled`, not useSuspenseQuery): most
// apps most of the time have nothing to diagnose, so this should never
// fire on a normal page load, only when DiagnosisPanel actually renders
// (a failed attempt or a crashlooping app) or an operator expands it.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import type { Diagnosis, DiagnosisFix } from '../types/diagnosis'
import {
  StaleFixError,
  envBinding,
  patchApp,
  readyEnvChanges,
  stillOffered,
  type EnvBinding,
} from '../lib/diagnosisFix'
import { createAppConnection, appConnectionKeys } from './appConnections'
import { appKeys, fetchApp, updateApp, useImageWarningToast } from './apps'
import { triggerBuild } from './builds'
import { applyTriggerDeployResult, triggerDeploy } from './deploys'
import { setGitBuild } from './gitBuildSettings'
import { fetchGitSource, gitSourceKeys } from './gitSources'
import { apiRequest } from '../lib/apiRequest'

export const diagnosisKeys = {
  detail: (appName: string, deployId?: string) =>
    [...appKeys.detail(appName), 'diagnosis', deployId ?? 'latest'] as const,
}

export async function fetchDiagnosis(
  appName: string,
  deployId?: string,
  signal?: AbortSignal,
): Promise<Diagnosis> {
  let url = `/api/v1/apps/${encodeURIComponent(appName)}/diagnose`
  if (deployId) {
    url += `?deploy_id=${encodeURIComponent(deployId)}`
  }
  return apiRequest<Diagnosis>(url, {
    fallbackMessage: 'fetch diagnosis failed',
    signal,
  })
}

export function diagnosisQueryOptions(appName: string, deployId?: string) {
  return queryOptions({
    queryKey: diagnosisKeys.detail(appName, deployId),
    queryFn: ({ signal }) => fetchDiagnosis(appName, deployId, signal),
  })
}

export function useDiagnosis(
  appName: string,
  deployId: string | undefined,
  enabled: boolean,
) {
  return useQuery({ ...diagnosisQueryOptions(appName, deployId), enabled })
}

const GIT_BUILD_PATH = 'git_source.build_path'

// A Dockerfile path fix edits the git source, not the app resource, so it
// goes through the build settings endpoint and redeploys with a fresh build.
async function applyBuildPathFix(
  queryClient: QueryClient,
  appName: string,
  from: string,
  to: string,
  redeploy: boolean,
) {
  const gs = await fetchGitSource(appName)
  if (from !== '' && gs.build_path && gs.build_path !== from) {
    throw new StaleFixError(`Dockerfile path is ${gs.build_path}`)
  }
  const saved = await setGitBuild(appName, {
    build_type: gs.build_type,
    build_path: to,
    base_directory: gs.base_directory ?? '',
  })
  queryClient.setQueryData(gitSourceKeys.detail(appName), saved)
  if (redeploy) {
    await triggerBuild(appName, {
      repoUrl: saved.repo_url,
      ref: saved.branch,
      buildType: saved.build_type,
      buildPath: saved.build_path,
      baseDirectory: saved.base_directory,
    })
  }
}

export interface ApplyDiagnosisFixInput {
  fix: DiagnosisFix
  inputs: Record<string, string>
  redeploy: boolean
}

// Applies a fix client side through the ordinary app update path: fetch the
// current app, patch the fields the fix names, PUT it back with the caller's
// own permissions, then optionally redeploy. deployId is the attempt the fix
// was diagnosed for.
export function useApplyDiagnosisFix(appName: string, deployId?: string) {
  const queryClient = useQueryClient()
  const warnImage = useImageWarningToast()
  return useMutation({
    mutationFn: async ({ fix, inputs, redeploy }: ApplyDiagnosisFixInput) => {
      const pathChange = fix.changes.find((c) => c.field === GIT_BUILD_PATH)
      if (pathChange) {
        await applyBuildPathFix(
          queryClient,
          appName,
          pathChange.from,
          pathChange.to,
          redeploy,
        )
        return
      }
      const ready = readyEnvChanges(fix.changes)
      if (ready.length > 0) {
        const now = await fetchDiagnosis(appName, deployId)
        const gone = ready.find((c) => !stillOffered(now, c))
        if (gone)
          throw new StaleFixError(`${gone.field} is no longer suggested`)
      }
      const current = await fetchApp(appName)
      const saved = await updateApp(patchApp(current, fix.changes, inputs))
      warnImage(saved)
      queryClient.setQueryData(appKeys.detail(appName), saved)
      if (redeploy) {
        const result = await triggerDeploy(appName, { image: saved.image })
        applyTriggerDeployResult(queryClient, appName, result)
      }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: [...appKeys.detail(appName), 'diagnosis'],
      })
    },
  })
}

export interface ConnectDatabaseFixInput {
  database: string
  envVar: string
  // What the dialog showed under envVar; a visible difference now refuses.
  // Hidden and secret values only compare by presence, and the form says so.
  shown: EnvBinding
  redeploy: boolean
}

// Connects a database through the ordinary connections route, then redeploys.
export function useConnectDatabaseFix(appName: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: async (input: ConnectDatabaseFixInput) => {
      const { database, envVar, shown, redeploy } = input
      const current = await fetchApp(appName)
      const now = envBinding(current, envVar)
      if (JSON.stringify(now) !== JSON.stringify(shown)) {
        throw new StaleFixError(`${envVar} changed`)
      }
      await createAppConnection(appName, { database, envVar })
      if (!redeploy) return
      try {
        const result = await triggerDeploy(appName, { image: current.image })
        applyTriggerDeployResult(queryClient, appName, result)
      } catch (error) {
        const reason = error instanceof Error ? error.message : String(error)
        throw new Error(
          `${database} was connected as ${envVar}, but the redeploy failed: ${reason}`,
          { cause: error },
        )
      }
    },
    onSettled: () => {
      void queryClient.invalidateQueries({
        queryKey: appKeys.detail(appName),
      })
      void queryClient.invalidateQueries({
        queryKey: appConnectionKeys.list(appName),
      })
    },
  })
}
