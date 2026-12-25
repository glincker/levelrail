import {
  useMutation,
  useQueryClient,
  type MutationMeta,
  type QueryKey,
  type UseMutationResult,
} from '@tanstack/react-query'

type InvalidateSpec<TData, TVars> =
  QueryKey[] | ((vars: TVars, data: TData) => QueryKey[])

export interface ApiMutationOptions<TData, TVars, TError = Error> {
  fn: (vars: TVars) => Promise<TData>
  invalidate: InvalidateSpec<TData, TVars>
  // For refusals that mean the cached copy is stale too.
  invalidateOnError?: QueryKey[] | ((vars: TVars) => QueryKey[])
  onSuccess?: (data: TData, vars: TVars) => void | Promise<unknown>
  onError?: (error: TError, vars: TVars) => void
  meta?: MutationMeta
  gcTime?: number
}

// Awaits the refetches so mutateAsync resolves with fresh data, which is the
// behavior of the hand-written onSuccess handlers this replaces.
export function useApiMutation<TData, TVars = void, TError = Error>({
  fn,
  invalidate,
  invalidateOnError,
  onSuccess,
  onError,
  meta,
  gcTime,
}: ApiMutationOptions<TData, TVars, TError>): UseMutationResult<
  TData,
  TError,
  TVars
> {
  const queryClient = useQueryClient()
  return useMutation<TData, TError, TVars>({
    mutationFn: fn,
    meta,
    ...(gcTime === undefined ? {} : { gcTime }),
    onSuccess: async (data, vars) => {
      const keys =
        typeof invalidate === 'function' ? invalidate(vars, data) : invalidate
      await Promise.all(
        keys.map((queryKey) => queryClient.invalidateQueries({ queryKey })),
      )
      await onSuccess?.(data, vars)
    },
    onError: async (error, vars) => {
      const stale =
        typeof invalidateOnError === 'function'
          ? invalidateOnError(vars)
          : (invalidateOnError ?? [])
      await Promise.all(
        stale.map((queryKey) => queryClient.invalidateQueries({ queryKey })),
      )
      onError?.(error, vars)
    },
  })
}
