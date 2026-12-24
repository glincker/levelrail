import { useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import { databaseKeys } from './databases'
import { IacIssuesError, type IacApplyResult, type IacIssue } from './iac'
import { projectKeys } from './projects'
import { useApiMutation } from './useApiMutation'

export interface ProjectImportItem {
  kind: string
  name: string
}

export interface ProjectImportConflict extends ProjectImportItem {
  detail: string
}

export interface ProjectImportPlan {
  project: string
  source_project: string
  source_version: string
  secrets_included: boolean
  secrets_applied: boolean
  data_files?: string[]
  creates: ProjectImportItem[]
  conflicts: ProjectImportConflict[]
  manual_steps: string[]
  warnings?: string[]
  hash?: string
}

export interface ProjectImportResponse {
  plan: ProjectImportPlan
  result?: IacApplyResult
}

export interface ProjectImportArgs {
  file: File
  rename: string
  passphrase: string
  /** Hash of the reviewed plan; the server refuses an import without it. */
  expectedPlanHash?: string
}

/** The file is not a gzip stream, so it cannot be an .lrx archive. */
export class NotAnArchiveError extends Error {}

function readAs(
  blob: Blob,
  how: 'readAsArrayBuffer' | 'readAsDataURL',
): Promise<string | ArrayBuffer> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result ?? '')
    reader.onerror = () =>
      reject(reader.error ?? new Error('could not read the file'))
    reader[how](blob)
  })
}

// Checks the gzip magic first, so a wrong pick is caught before a long upload.
async function archiveBase64(file: File): Promise<string> {
  const head = new Uint8Array(
    (await readAs(file.slice(0, 2), 'readAsArrayBuffer')) as ArrayBuffer,
  )
  if (head[0] !== 0x1f || head[1] !== 0x8b) throw new NotAnArchiveError()
  const url = (await readAs(file, 'readAsDataURL')) as string
  return url.slice(url.indexOf(',') + 1)
}

async function send(
  path: string,
  args: ProjectImportArgs,
): Promise<ProjectImportResponse> {
  const res = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    cache: 'no-store',
    body: JSON.stringify({
      archive: await archiveBase64(args.file),
      rename: args.rename.trim() || undefined,
      passphrase: args.passphrase || undefined,
      expected_plan_hash: args.expectedPlanHash,
    }),
  })
  if (res.ok) return (await res.json()) as ProjectImportResponse
  const body = (await res
    .clone()
    .json()
    .catch(() => null)) as {
    plan?: ProjectImportPlan
    issues?: IacIssue[]
  } | null
  // A 409 with a plan means new conflicts appeared since the review.
  if (res.status === 409 && body?.plan) return { plan: body.plan }
  if (res.status === 422 && body?.issues?.length) {
    throw new IacIssuesError(body.issues)
  }
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `import failed: ${String(res.status)}`),
  )
}

const CHANGED = [projectKeys.all, appKeys.all, databaseKeys.all]

// gcTime 0 keeps the passphrase out of the mutation cache once the dialog is gone.
export function usePlanProjectImport() {
  return useApiMutation({
    meta: { errorToast: false },
    gcTime: 0,
    invalidate: [],
    fn: (args: ProjectImportArgs) => send('/api/v1/projects/import/plan', args),
  })
}

export function useImportProject() {
  const queryClient = useQueryClient()
  return useApiMutation({
    meta: { errorToast: false },
    gcTime: 0,
    invalidate: CHANGED,
    fn: (args: ProjectImportArgs) => send('/api/v1/projects/import', args),
    // A lost connection can hide an import that did create resources.
    onError: () => {
      for (const queryKey of CHANGED) {
        void queryClient.invalidateQueries({ queryKey })
      }
    },
  })
}

// ref: 44b519e4c706
