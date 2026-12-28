import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface CommitSigning {
  required: boolean
  allowed_keys: string[]
}

const signingKey = (app: string) =>
  [...appKeys.detail(app), 'commit-signing'] as const

const signingPath = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/commit-signing`

async function readSigning(res: Response): Promise<CommitSigning> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `commit signing request failed: ${String(res.status)}`,
      ),
    )
  }
  return (await res.json()) as CommitSigning
}

export function useCommitSigning(app: string) {
  return useQuery({
    queryKey: signingKey(app),
    queryFn: async ({ signal }) =>
      readSigning(
        await fetch(signingPath(app), { signal: readSignal(signal) }),
      ),
  })
}

export function useSetCommitSigning(app: string) {
  const queryClient = useQueryClient()
  return useApiMutation<CommitSigning, CommitSigning>({
    meta: { errorToast: false },
    fn: async (body) =>
      readSigning(
        await fetch(signingPath(app), {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        }),
      ),
    invalidate: [],
    onSuccess: (saved) => {
      queryClient.setQueryData(signingKey(app), saved)
    },
  })
}

// ref: be2990257d3d
