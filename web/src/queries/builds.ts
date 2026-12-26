// Query-key-free fetcher/mutation for POST /api/v1/apps/{name}/builds
// (internal/api/builds.go's handleTriggerBuild): the "build an image
// from a git source, then deploy it" counterpart to queries/deploys.ts's
// triggerDeploy ("deploy an already-built image tag"). Kept in its own
// module for the same reason queries/deploys.ts is: a distinct request
// shape and a distinct backend route, even though both ultimately update
// the same app resource.
//
// The build runs asynchronously on the server: handleTriggerBuild
// returns as soon as the deploy attempt is recorded, well before the
// build itself has done any work, so this call's response carries only
// the attempt id, never a built image or an updated app. Poll
// deployAttemptKeys.list(appName) or tail GET .../deploys/{id}/logs to
// observe progress and the eventual outcome.

import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRouter } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { toast, toastAction } from '@/components/ui/toast'
import { deployKeys } from './deploys'
import { deployAttemptKeys } from './deployAttempts'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { NodeWait } from '../types/deployAttempt'

export interface TriggerBuildInput {
  /** Not required by the backend when buildType is "image": nothing gets cloned. */
  repoUrl: string
  /** Not required by the backend when buildType is "image", see repoUrl. */
  ref: string
  /** Defaults to the app's own name on the backend when omitted. */
  imageRepo?: string
  /** Defaults to "dockerfile" on the backend when omitted. */
  buildType?: string
  buildPath?: string
  /** Subdirectory of the repo to build from, for a monorepo. Not
   *  meaningful when buildType is "image". */
  baseDirectory?: string
  /** Required when, and only meaningful for, buildType "image": the
   *  prebuilt registry reference to deploy as-is, no build at all. */
  image?: string
  /** Dockerfile build-time ARG values. Only meaningful when buildType
   *  is "dockerfile". */
  buildArgs?: Record<string, string>
  /** The wizard's own pre-flight POST /api/v1/build/detect result for
   *  this exact repo/ref, e.g. "Node.js", passed through purely to be
   *  stored on the resulting deploy attempt (see
   *  internal/api/builds.go's triggerBuildRequest.DetectedFramework).
   *  This call never re-runs detection itself. */
  detectedFramework?: string
  /** Builds a previously uploaded archive instead of a git checkout; repoUrl and ref stay empty. */
  uploadHash?: string
  /** Skips the BuildKit layer cache; the backend accepts it for dockerfile builds only. */
  noCache?: boolean
  /** The deploy attempt this build retries or rebuilds, recorded for rerun lineage. */
  rerunOf?: string
}

// TriggerBuildResult mirrors internal/api/builds.go's own
// triggerBuildResponse: id is the deploy_attempts row's own id
// (deploy_attempts.go's deployAttemptResource uses the same "id" tag for
// the identical field), empty when attempt recording itself failed
// (see beginBuildDeployAttempt's own doc comment on why that never
// blocks the build).
export interface TriggerBuildResult {
  id?: string
  /** Set when the build waits for the app's offline server. */
  waiting_for_node?: NodeWait
  /** Set when the build connected a git source, or kept a different one. */
  git_source_note?: string
}

export async function triggerBuild(
  appName: string,
  input: TriggerBuildInput,
): Promise<TriggerBuildResult> {
  const build: {
    type?: string
    path?: string
    base_directory?: string
    image?: string
    args?: Record<string, string>
  } = {}
  if (input.buildType) build.type = input.buildType
  if (input.buildPath) build.path = input.buildPath
  if (input.baseDirectory) build.base_directory = input.baseDirectory
  if (input.image) build.image = input.image
  if (input.buildArgs && Object.keys(input.buildArgs).length > 0) {
    build.args = input.buildArgs
  }

  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/builds`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        ...(input.repoUrl ? { repo_url: input.repoUrl } : {}),
        ...(input.ref ? { ref: input.ref } : {}),
        ...(input.uploadHash ? { upload_hash: input.uploadHash } : {}),
        ...(input.noCache ? { no_cache: true } : {}),
        ...(input.rerunOf ? { rerun_of: input.rerunOf } : {}),
        ...(input.imageRepo ? { image_repo: input.imageRepo } : {}),
        ...(Object.keys(build).length > 0 ? { build } : {}),
        ...(input.detectedFramework
          ? { detected_framework: input.detectedFramework }
          : {}),
      }),
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `trigger build failed: ${res.status}`),
    )
  }
  return (await res.json()) as TriggerBuildResult
}

// On success, invalidates the deploy status query and the deploy-
// attempts history list: the build itself hasn't finished yet (see this
// module's own doc comment), so there is no updated app or static site
// to write into the cache, only a new "running" deploy_attempts row
// (this response's own id) for the attempts list and log viewer to pick
// up. Callers should treat onSuccess as "the build was triggered," not
// "the build finished."
export function useTriggerBuild(appName: string) {
  const queryClient = useQueryClient()
  const router = useRouter({ warn: false })
  const { t } = useTranslation('deploys')
  return useMutation({
    mutationFn: (input: TriggerBuildInput) => triggerBuild(appName, input),
    onSuccess: (result) => {
      if (result.git_source_note) {
        toast.add({
          title: t('gitSource.title'),
          description: result.git_source_note,
          type: 'info',
          timeout: 0,
          actionProps: toastAction(t('gitSource.open'), () => {
            void router?.navigate({
              to: '/apps/$name/source',
              params: { name: appName },
            })
          }),
        })
      }
      void queryClient.invalidateQueries({
        queryKey: deployKeys.status(appName),
      })
      void queryClient.invalidateQueries({
        queryKey: deployAttemptKeys.list(appName),
      })
    },
  })
}
