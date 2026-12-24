import { useState } from 'react'
import { useQuery, useSuspenseQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CodeBlock } from '@/components/ui/code-block'
import { cloudflareTunnelSettingsQueryOptions } from '../../queries/cloudflareTunnel'
import { httpsStatusQueryOptions } from '../../queries/httpsStatus'
import { BrandIcon } from '../BrandIcon'
import { isLanHost } from '../../lib/urlReachability'
import { CloudflareTunnelCard } from '../CloudflareTunnelCard'
import { EnableHttpsCard } from '../EnableHttpsCard'
import { ChoiceGroup } from '../settings/ChoiceGroup'

const DEFAULT_PORT = '8080'

function TunnelPanel() {
  const { data } = useSuspenseQuery(cloudflareTunnelSettingsQueryOptions())
  return <CloudflareTunnelCard settings={data} />
}

/** AddressStep reuses the HTTPS and tunnel cards; on a home network it says the LAN address already works. */
export default function AddressStep() {
  const { t } = useTranslation('onboarding')
  const [method, setMethod] = useState<'domain' | 'tunnel'>('domain')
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
      {isLanHost(host) && !isPrivate ? (
        <p className="text-sm text-muted-foreground">
          {t('address.lan', { host })}
        </p>
      ) : null}
      {isPrivate && method === 'domain' ? (
        <div className="space-y-1.5">
          <p className="text-sm text-muted-foreground">
            {t('address.tunnelHint', { port })}
          </p>
          <CodeBlock code={tunnel} label={t('address.tunnelLabel')} />
        </div>
      ) : null}
      <ChoiceGroup
        label={t('address.method')}
        value={method}
        options={[
          { value: 'domain', label: t('address.domain') },
          {
            value: 'tunnel',
            label: t('address.tunnel'),
            sample: <BrandIcon name="cloudflare" className="size-5" />,
          },
        ]}
        onChange={setMethod}
        defaultLabel=""
        recommendedLabel=""
      />
      {method === 'domain' ? <EnableHttpsCard /> : <TunnelPanel />}
    </div>
  )
}

// ref: d0c56bdc981e
