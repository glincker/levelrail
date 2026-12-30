// Drop deploy: upload a zip to POST /api/v1/apps/{name}/uploads, then build it.

import i18n from 'i18next'
import { HeldCleanupError } from '../lib/dropError'
import { PENDING_IMAGE_TAG } from '../lib/newApp'
import { xhrUpload } from '../lib/xhrUpload'
import { createApp, deleteApp } from './apps'
import { triggerBuild } from './builds'

export const STATIC_SITE_PORT = 80

export interface SiteUpload {
  hash: string
  file_count: number
  has_index?: boolean
  site_root?: string
}

export function uploadSiteZip(
  appName: string,
  body: Blob,
  onProgress: (fraction: number) => void,
): Promise<SiteUpload> {
  return xhrUpload<SiteUpload>(
    `/api/v1/apps/${encodeURIComponent(appName)}/uploads`,
    body,
    'application/zip',
    onProgress,
  )
}

/** How an uploaded zip is built: static serves it as is, railpack detects the stack. */
export type UploadBuildType = 'static' | 'railpack' | 'dockerfile'

export type DropStage = 'creating' | 'uploading' | 'publishing'

export interface PublishDroppedSiteInput {
  appName: string
  /** True when the app does not exist yet and should be created first. */
  create: boolean
  zip: Blob
  /** Defaults to a static site on port 80. */
  buildType?: UploadBuildType
  port?: number
  onStage: (stage: DropStage) => void
  onProgress: (fraction: number) => void
}

export interface PublishDroppedSiteResult {
  deployId: string
  upload: SiteUpload
}

/** Creates the app if asked, uploads the zip and starts the build. An app created here is removed again if the upload fails. */
export async function publishDroppedSite(
  input: PublishDroppedSiteInput,
): Promise<PublishDroppedSiteResult> {
  const { appName } = input
  if (input.create) {
    input.onStage('creating')
    await createApp({
      name: appName,
      image: `${appName}${PENDING_IMAGE_TAG}`,
      port: input.port ?? STATIC_SITE_PORT,
    })
  }
  try {
    input.onStage('uploading')
    const upload = await uploadSiteZip(appName, input.zip, input.onProgress)
    input.onStage('publishing')
    const built = await triggerBuild(appName, {
      repoUrl: '',
      ref: '',
      buildType: input.buildType ?? 'static',
      uploadHash: upload.hash,
    })
    return { deployId: built.id ?? '', upload }
  } catch (err) {
    if (input.create) {
      const cleanup = await deleteApp(appName).catch(() => undefined)
      if (cleanup?.pendingApproval)
        throw new HeldCleanupError(
          err,
          i18n.t('common:deleteApp.heldTitle', { name: appName }),
        )
    }
    throw err
  }
}
