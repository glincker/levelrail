import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

// Matches imagelife.TagRule in internal/imagelife/tagprotect.go.
export interface ProtectedTagRule {
  scope: string
  pattern: string
}

export const GLOBAL_SCOPE = 'global'

export const protectedTagKeys = {
  list: () => ['image-protected-tags'] as const,
}

const PATH = '/api/v1/images/protected-tags'

async function rules(res: Response, what: string): Promise<ProtectedTagRule[]> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  const body = (await res.json()) as { rules?: ProtectedTagRule[] }
  return body.rules ?? []
}

export function useProtectedTags(enabled = true) {
  return useQuery({
    queryKey: protectedTagKeys.list(),
    enabled,
    retry: false,
    queryFn: async ({ signal }) =>
      rules(await fetch(PATH, { signal }), 'fetch protected tags'),
  })
}

export function useAddProtectedTag() {
  return useApiMutation<ProtectedTagRule[], ProtectedTagRule>({
    meta: { errorToast: false },
    invalidate: [protectedTagKeys.list()],
    fn: async (rule) =>
      rules(
        await fetch(PATH, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(rule),
        }),
        'protect tag',
      ),
  })
}

export function useRemoveProtectedTag() {
  return useApiMutation<ProtectedTagRule[], ProtectedTagRule>({
    meta: { errorToast: false },
    invalidate: [protectedTagKeys.list()],
    fn: async (rule) => {
      const qs = new URLSearchParams({
        scope: rule.scope,
        pattern: rule.pattern,
      })
      return rules(
        await fetch(`${PATH}?${qs.toString()}`, { method: 'DELETE' }),
        'unprotect tag',
      )
    },
  })
}

// ref: b6ca49726765
