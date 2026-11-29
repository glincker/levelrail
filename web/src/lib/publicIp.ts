import { useServerAddress, type ServerAddress } from '../queries/serverAddress'

export interface PublicIpState {
  status: 'loading' | 'known' | 'unknown'
  ip?: string
}

// One answer for "what is this server's public IP" so Domains and the Start tab agree.
export function publicIpState(
  address: Pick<ServerAddress, 'ipv4' | 'ipv6'> | undefined,
  loading: boolean,
): PublicIpState {
  if (!address) return loading ? { status: 'loading' } : { status: 'unknown' }
  const ip = address.ipv4 || address.ipv6
  return ip ? { status: 'known', ip } : { status: 'unknown' }
}

export function usePublicIp(): PublicIpState {
  const { data, isLoading } = useServerAddress()
  return publicIpState(data, isLoading)
}
