import { useQuery } from '@tanstack/react-query'
import { domainsQueryOptions } from '../../queries/domains'
import { LazyCloudflareBadge } from '../cloudflareSource/lazy'

// Reads the shared domains list, so no extra request per chip.
export function DomainSourceChip({ domain }: Readonly<{ domain: string }>) {
  const { data } = useQuery(domainsQueryOptions())
  const row = data?.find((d) => d.domain === domain)
  return row ? <LazyCloudflareBadge row={row} /> : null
}

// ref: 5eda34015082
