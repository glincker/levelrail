// Apart from branchDeploys.ts so that only the lazy preview dialog loads the zip code.

import { buildZip, type DropSelection } from '../lib/zipSite'
import type { BranchDeploy, FolderPreviewBuild } from '../types/branchDeploy'
import {
  branchDeployFailure,
  branchDeployKeys,
  branchDeploysUrl,
} from './branchDeploys'
import { uploadSiteZip } from './dropDeploy'
import { useApiMutation } from './useApiMutation'

export type FolderPreviewStage = 'packing' | 'uploading' | 'starting'

export interface FolderPreviewInput {
  name: string
  build: FolderPreviewBuild
  selection: DropSelection
  onStage: (stage: FolderPreviewStage) => void
  onProgress: (fraction: number) => void
}

/** Uploads a folder or zip and starts a preview of it; the list then polls until it is up. */
export function useCreateFolderPreview(appName: string) {
  return useApiMutation<BranchDeploy, FolderPreviewInput>({
    invalidate: [branchDeployKeys.detail(appName)],
    fn: async ({ name, build, selection, onStage, onProgress }) => {
      onStage('packing')
      const zip =
        selection.kind === 'zip'
          ? selection.file
          : await buildZip(selection.files)
      onStage('uploading')
      const upload = await uploadSiteZip(appName, zip, onProgress)
      onStage('starting')
      const res = await fetch(`${branchDeploysUrl(appName)}/local`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          name,
          upload_hash: upload.hash,
          build: { type: build },
        }),
      })
      if (!res.ok) throw await branchDeployFailure(res, 'start folder preview')
      return (await res.json()) as BranchDeploy
    },
  })
}

// ref: fa6bc07343f7
