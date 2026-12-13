import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../../lib/apiError'
import { useApiMutation } from '../../queries/useApiMutation'

// Matches brokerResource in internal/api/apps_credential_brokers.go; it names the secret, never a value.
export interface BrokerRoute {
  name: string
  upstream: string
  header: string
  value_prefix?: string
  stored_key: string
  base_url_env?: string
  key_env?: string
}

export const credentialBrokerKeys = {
  list: (app: string) => ['credential-brokers', app] as const,
}

async function fail(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
  )
}

export function useCredentialBrokers(app: string) {
  return useQuery({
    queryKey: credentialBrokerKeys.list(app),
    retry: false,
    queryFn: async (): Promise<BrokerRoute[]> => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(app)}/credential-brokers`,
      )
      if (!res.ok) return fail(res, 'fetch credential brokers')
      const body = (await res.json()) as { routes?: BrokerRoute[] }
      return body.routes ?? []
    },
  })
}

export function useSetCredentialBroker(app: string) {
  return useApiMutation<BrokerRoute, BrokerRoute>({
    meta: { errorToast: false },
    invalidate: [credentialBrokerKeys.list(app)],
    fn: async (route) => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(app)}/credential-brokers`,
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(route),
        },
      )
      if (!res.ok) return fail(res, 'save credential broker')
      return (await res.json()) as BrokerRoute
    },
  })
}

export function useDeleteCredentialBroker(app: string) {
  return useApiMutation<void, string>({
    meta: { errorToast: false },
    invalidate: [credentialBrokerKeys.list(app)],
    fn: async (route) => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(app)}/credential-brokers/${encodeURIComponent(route)}`,
        { method: 'DELETE' },
      )
      if (!res.ok) return fail(res, 'remove credential broker')
    },
  })
}

// ref: ba645b4713d8
