import { useQuery } from '@tanstack/react-query'
import { RenewCertificateButton } from '@/components/RenewCertificateButton'
import { useAbilities } from '@/hooks/useAbilities'
import { certificatesQueryOptions } from '@/queries/certificates'

/** Renews one domain's certificate; nothing when no app owns the domain. */
export function RenewCertAction({ domain }: { domain: string }) {
  const { can } = useAbilities()
  if (!can('root')) return null
  return <Renew domain={domain} />
}

function Renew({ domain }: { domain: string }) {
  const certs = useQuery({ ...certificatesQueryOptions(), retry: false })
  const app = certs.data?.find((c) => c.domain === domain)?.apps?.[0]
  return app ? <RenewCertificateButton appName={app} domain={domain} /> : null
}

// ref: 07bfde81396b
