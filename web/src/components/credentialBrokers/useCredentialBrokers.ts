import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../../lib/apiRequest'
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

const request = <T>(
  url: string,
  what: string,
  options?: { method?: string; body?: unknown },
) => apiRequest<T>(url, { ...options, fallbackMessage: `${what} failed` })

export function useCredentialBrokers(app: string) {
  return useQuery({
    queryKey: credentialBrokerKeys.list(app),
    retry: false,
    queryFn: async (): Promise<BrokerRoute[]> => {
      const body = await request<{ routes?: BrokerRoute[] }>(
        `/api/v1/apps/${encodeURIComponent(app)}/credential-brokers`,
        'fetch credential brokers',
      )
      return body.routes ?? []
    },
  })
}

export function useSetCredentialBroker(app: string) {
  return useApiMutation<BrokerRoute, BrokerRoute>({
    meta: { errorToast: false },
    invalidate: [credentialBrokerKeys.list(app)],
    fn: async (route) => {
      return request<BrokerRoute>(
        `/api/v1/apps/${encodeURIComponent(app)}/credential-brokers`,
        'save credential broker',
        { method: 'PUT', body: route },
      )
    },
  })
}

export function useDeleteCredentialBroker(app: string) {
  return useApiMutation<void, string>({
    meta: { errorToast: false },
    invalidate: [credentialBrokerKeys.list(app)],
    fn: async (route) => {
      await request(
        `/api/v1/apps/${encodeURIComponent(app)}/credential-brokers/${encodeURIComponent(route)}`,
        'remove credential broker',
        { method: 'DELETE' },
      )
    },
  })
}

// ref: ba645b4713d8
