import { ApiError, readErrorMessage } from './apiError'
import {
  cleanupParams,
  leftovers,
  type CleanupKind,
  type RemovalResult,
} from '../queries/removalPlan'

export interface CascadeDeleteArgs {
  id: string
  cascade: boolean
  /** What else to remove outside the deleted apps; only sent with cascade. */
  cleanup?: CleanupKind[]
}

interface CascadeFailure {
  kind: string
  name: string
  error: string
}

interface CascadeProgress {
  failed?: CascadeFailure[]
  cleanup?: RemovalResult[] | null
}

// DELETE with ?cascade=true answers 207 when some members could not be
// removed. The container is kept in that case and repeating the request
// resumes, so the failures are surfaced as an error instead of a success.
export async function deleteWithCascade(
  path: string,
  args: CascadeDeleteArgs,
  failureMessage: string,
): Promise<void> {
  await deleteWithCleanup(path, args, failureMessage)
}

/** deleteWithCascade that also returns the chosen cleanup items that stayed. */
export async function deleteWithCleanup(
  path: string,
  { id, cascade, cleanup }: CascadeDeleteArgs,
  failureMessage: string,
): Promise<RemovalResult[]> {
  const query = cascade
    ? `?${['cascade=true', ...cleanupParams(cleanup ?? [])].join('&')}`
    : ''
  const res = await fetch(`${path}/${encodeURIComponent(id)}${query}`, {
    method: 'DELETE',
  })
  if (res.status === 207) {
    const body = (await res.json()) as CascadeProgress
    const detail = [
      ...(body.failed ?? []).map((f) => `${f.kind} ${f.name}: ${f.error}`),
      ...leftovers(body.cleanup).map(
        (r) => `${r.app} ${r.kind} ${r.name ?? ''}: ${r.message ?? r.state}`,
      ),
    ].join('; ')
    throw new ApiError(res.status, detail || failureMessage)
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${failureMessage}: ${res.status}`),
    )
  }
  if (res.status !== 200) return []
  const body = (await res.json().catch(() => null)) as CascadeProgress | null
  return leftovers(body?.cleanup)
}
