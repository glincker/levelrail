// /api/v1/proxy-repos: proxy configuration kept in Git, checked and never applied.
import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export type ProxyEngine = 'nginx' | 'haproxy' | 'traefik'
export type ProxyVerdict = 'passed' | 'failed' | 'could_not_check'

export interface ProxyRepoFinding {
  file?: string
  line?: number
  message: string
  snippet?: string[]
  snippet_start?: number
}

export interface ProxyRelease {
  id: string
  commit: string
  author: string
  trigger: string
  state: string
  verdict: ProxyVerdict
  file_hash: string
  image: string
  findings: ProxyRepoFinding[]
  output: string
  created_at: string
}

export interface ProxyRepo {
  id: string
  name: string
  repo_url: string
  branch: string
  path: string
  engine: ProxyEngine
  target: string
  connection_id: string
  mode: string
  enabled: boolean
  created_by: string
  created_at: string
  last_checked_at?: string
  last_error: string
  last_commit: string
  latest?: ProxyRelease
}

export interface ProxyRepoRequest {
  name: string
  repo_url: string
  branch: string
  path: string
  engine: ProxyEngine
  target: string
  connection_id: string
}

const keys = {
  all: ['proxyRepos'] as const,
  releases: (name: string) => ['proxyRepos', 'releases', name] as const,
}

const base = '/api/v1/proxy-repos'
const path = (name: string) => `${base}/${encodeURIComponent(name)}`

export const proxyReposQueryOptions = () =>
  queryOptions({
    queryKey: keys.all,
    queryFn: ({ signal }) =>
      apiRequest<ProxyRepo[]>(base, {
        signal,
        fallbackMessage: 'list proxy repositories failed',
      }),
  })

export const useProxyRepos = () => useQuery(proxyReposQueryOptions())

export const useProxyReleases = (name: string) =>
  useQuery({
    queryKey: keys.releases(name),
    queryFn: ({ signal }) =>
      apiRequest<ProxyRelease[]>(`${path(name)}/releases`, {
        signal,
        fallbackMessage: 'list proxy releases failed',
      }),
  })

// A failed check is recorded on the repository, so errors refresh the list too.
function useProxyRepoMutation<V, R>(fn: (vars: V) => Promise<R>) {
  return useApiMutation({
    fn,
    invalidate: [keys.all],
    invalidateOnError: [keys.all],
  })
}

export const useConnectProxyRepo = () =>
  useProxyRepoMutation((body: ProxyRepoRequest) =>
    apiRequest<ProxyRepo>(base, {
      method: 'POST',
      body,
      fallbackMessage: 'connect proxy repository failed',
    }),
  )

export const useCheckProxyRepo = () =>
  useProxyRepoMutation((name: string) =>
    apiRequest<ProxyRelease>(`${path(name)}/check`, {
      method: 'POST',
      fallbackMessage: 'check proxy repository failed',
    }),
  )

export const useDisconnectProxyRepo = () =>
  useProxyRepoMutation((name: string) =>
    apiRequest<ProxyRepo>(path(name), {
      method: 'DELETE',
      fallbackMessage: 'disconnect proxy repository failed',
    }),
  )

// ref: 523020620b8d
