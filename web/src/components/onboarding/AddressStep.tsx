import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CodeBlock } from '@/components/ui/code-block'
import { httpsStatusQueryOptions } from '../../queries/httpsStatus'
import { isLanHost } from '../../lib/urlReachability'
import { EnableHttpsCard } from '../EnableHttpsCard'

const DEFAULT_PORT = '8080'

/** AddressStep reuses the HTTPS card; on a home network it says the LAN address already works. */
export default function AddressStep() {
  const { t } = useTranslation('onboarding')
  const host = window.location.hostname
  const https = useQuery({ ...httpsStatusQueryOptions(), retry: false })
  // An issued certificate or a public URL means a plain browser visit already works.
  const isPrivate =
    https.data !== undefined &&
    https.data.state !== 'issued' &&
    !https.data.dashboard_url
  const port = window.location.port || DEFAULT_PORT
  const server = https.data?.public_host || t('address.tunnelHost')
  const tunnel = `ssh -L ${port}:127.0.0.1:${port} ${t('address.tunnelUser')}@${server}`
  return (
    <div className="space-y-3">
      {isLanHost(host) ? (
        <p className="text-sm text-muted-foreground">
          {t('address.lan', { host })}
        </p>
      ) : null}
      {isPrivate ? (
        <div className="space-y-1.5">
          <p className="text-xs text-muted-foreground">
            {t('address.tunnelHint', { port })}
          </p>
          <CodeBlock code={tunnel} label={t('address.tunnelLabel')} />
        </div>
      ) : null}
      <EnableHttpsCard />
    </div>
  )
}

// ref: d0c56bdc981e
