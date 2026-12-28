// POST /api/v1/import/k8s (internal/api/import_k8s.go): dry run first, then apply.

import { ApiError } from '../lib/apiError'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'

export type K8sSeverity = 'ignored-safe' | 'changes-behavior' | 'blocker'

export interface K8sFinding {
  kind: string
  name: string
  field: string
  reason: string
  severity: K8sSeverity
}

export interface K8sApp {
  name: string
  image: string
  port?: number
  replicas: number
  domains?: string[]
}

export interface K8sImportResponse {
  dry_run: boolean
  applied: boolean
  blockers: number
  apps: K8sApp[] | null
  findings: K8sFinding[] | null
  result?: {
    results:
      { kind: string; name: string; status: string; error?: string }[] | null
  }
  issues?: { line: number; message: string }[]
}

export interface K8sImportRequest {
  manifest: string
  dryRun: boolean
  force?: boolean
}

async function postImport(
  path: string,
  payload: unknown,
  { dryRun, force }: { dryRun: boolean; force?: boolean },
): Promise<K8sImportResponse> {
  const query = new URLSearchParams()
  if (dryRun) query.set('dry_run', 'true')
  if (force) query.set('force', 'true')
  const res = await fetch(`${path}?${query.toString()}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  })
  const body = (await res.json().catch(() => null)) as
    (K8sImportResponse & { error?: string }) | null
  // A refused apply answers 422 with the report itself, which says why.
  if (body && (res.ok || (res.status === 422 && body.apps !== undefined))) {
    return body
  }
  throw new ApiError(res.status, body?.error ?? `import failed: ${res.status}`)
}

function importK8s({ manifest, ...o }: K8sImportRequest) {
  return postImport('/api/v1/import/k8s', { manifest }, o)
}

export function useImportK8s() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: importK8s,
    invalidate: (vars) => (vars.dryRun ? [] : [appKeys.all]),
  })
}

export interface K8sClusterImportRequest {
  cluster: string
  namespace: string
  deployments: string[]
  dryRun: boolean
  force?: boolean
}

export function useImportK8sCluster() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: ({ cluster, namespace, deployments, ...o }: K8sClusterImportRequest) =>
      postImport(
        `/api/v1/import/k8s/cluster/${encodeURIComponent(cluster)}`,
        { namespace, deployments },
        o,
      ),
    invalidate: (vars) => (vars.dryRun ? [] : [appKeys.all]),
  })
}

// ref: 2e11b670e699
