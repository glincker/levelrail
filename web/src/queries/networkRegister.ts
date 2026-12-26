// IP and port register: GET /api/v1/network-register (internal/api/network_register.go).
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export type AddressScope =
  'public' | 'private' | 'shared' | 'loopback' | 'link_local' | 'hostname'

export type AddressSource =
  'server' | 'mesh' | 'gear' | 'provisioned' | 'interface'

export interface RegisterOwner {
  kind: 'server' | 'gear' | 'provisioned'
  id: string
  name: string
}

export interface RegisterAddress {
  address: string
  scope: AddressScope
  sources: AddressSource[]
  owners: string[]
  owner_refs?: RegisterOwner[]
  conflict: boolean
}

export interface RegisterPort {
  server: string
  server_id?: string
  port: number
  protocol: string
  app: string
  container_port: number
  conflict: boolean
}

export interface NetworkRegister {
  addresses: RegisterAddress[]
  ports: RegisterPort[]
}

export function useNetworkRegister(enabled: boolean) {
  return useQuery({
    queryKey: ['network-register'],
    enabled,
    queryFn: async ({ signal }): Promise<NetworkRegister> => {
      const res = await fetch('/api/v1/network-register', { signal })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `fetch register failed: ${res.status}`),
        )
      }
      return (await res.json()) as NetworkRegister
    },
  })
}

// ref: 02b9e8948d9a
