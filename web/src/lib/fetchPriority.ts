import type { QueryClient, QueryKey } from '@tanstack/react-query'

interface RefetchContext {
  client: QueryClient
  queryKey: QueryKey
  signal?: AbortSignal
}

// A poll of a painted page yields the connection to clicks. Invalidation follows a user's own
// change (deploy, save), so that refetch keeps normal priority.
export function fetchInit(ctx: RefetchContext): RequestInit {
  const state = ctx.client.getQueryState(ctx.queryKey)
  const background = state?.data !== undefined && !state.isInvalidated
  return { signal: ctx.signal, ...(background ? { priority: 'low' } : {}) }
}

// ref: 0026427e63ae
