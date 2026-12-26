import { Suspense, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon, LinkGlassIcon } from '@thesvg/ui-react'
import { CodeBlock } from '@/components/ui/code-block'
import { InlineDisclosure } from '@/components/ui/inline-disclosure'
import { Skeleton } from '@/components/ui/skeleton'
import {
  cloudflareTunnelSettingsQueryOptions,
  useCloudflareTunnelSettings,
} from '../../queries/cloudflareTunnel'
import { useDoctorReachability } from '../../queries/doctorReachability'
import { httpsStatusQueryOptions } from '../../queries/httpsStatus'
import { serverAddressQueryOptions } from '../../queries/serverAddress'
import { BrandIcon } from '../BrandIcon'
import { isLanHost } from '../../lib/urlReachability'
import { CloudflareTunnelCard } from '../CloudflareTunnelCard'
import { EnableHttpsCard } from '../EnableHttpsCard'
import { isOwnDomain } from '../domains/domainStats'
import { DomainMove, TunnelMove } from './AddressMove'
import { AppsDomainField } from './AppsDomainField'
import { DashboardAddressField } from './DashboardAddressField'
import { ChoiceGroup, type Choice } from '../settings/ChoiceGroup'

const DEFAULT_PORT = '8080'

type Method = 'domain' | 'free' | 'tunnel'

function TunnelPanel() {
  const { data } = useCloudflareTunnelSettings()
  return (
    <>
      <TunnelMove />
      <CloudflareTunnelCard settings={data} />
    </>
  )
}

// Advisory only: a slow or failed check renders nothing and blocks nothing.
function ReachVerdictNote() {
  const { t } = useTranslation('liftReach')
  const verdict = useDoctorReachability().data?.verdict
  if (!verdict) return null
  return (
    <div role="status" className="rounded-xl bg-muted/40 px-4 py-3 text-sm">
      <p className="font-medium">{t(`verdict.${verdict}.title`)}</p>
      <p className="text-muted-foreground">{t(`verdict.${verdict}.body`)}</p>
    </div>
  )
}

/** AddressStep offers an own domain, the name made from the server's address, or a tunnel; each one reuses its settings card. */
export default function AddressStep() {
  const { t } = useTranslation('onboarding')
  const [choice, setChoice] = useState<Method | null>(null)
  const host = window.location.hostname
  const https = useQuery({ ...httpsStatusQueryOptions(), retry: false })
  const address = useQuery({ ...serverAddressQueryOptions(), retry: false })
  const connector = useQuery({
    ...cloudflareTunnelSettingsQueryOptions(),
    retry: false,
  })
  // An issued certificate or a public URL means a plain browser visit already works.
  const isPrivate =
    https.data !== undefined &&
    https.data.state !== 'issued' &&
    !https.data.dashboard_url
  // A router or NAT blocks inbound 80 and 443, so the tunnel is the easy path.
  const natDefault = isPrivate && address.data?.behind_nat === true
  const freeName = https.data?.suggested_domain
  // Coming back, also at the new address, opens on what was set up before.
  const domain = https.data?.domain
  const ownDomain = isOwnDomain(domain) ? domain : undefined
  const saved: Method | undefined = connector.data?.enabled
    ? 'tunnel'
    : domain
      ? ownDomain
        ? 'domain'
        : 'free'
      : undefined
  const method =
    choice ??
    (saved === 'free' && !freeName ? undefined : saved) ??
    (natDefault ? 'tunnel' : 'domain')
  // Waiting avoids swapping the panel under someone who already started typing.
  if (
    choice === null &&
    (https.isPending || address.isPending || connector.isPending)
  )
    return <Skeleton className="h-64 w-full rounded-2xl" />
  const port = window.location.port || DEFAULT_PORT
  const server = https.data?.public_host || t('address.tunnelHost')
  const tunnel = `ssh -L ${port}:127.0.0.1:${port} ${t('address.tunnelUser')}@${server}`
  const options: Choice<Method>[] = [
    {
      value: 'domain',
      label: t('address.domain'),
      hint: t('address.domainHint'),
      isRecommended: !natDefault,
      sample: <GlobeGlassIcon aria-hidden="true" className="size-6" />,
    },
    ...(freeName
      ? [
          {
            value: 'free' as const,
            label: t('address.free'),
            hint: t('address.freeHint'),
            sample: <LinkGlassIcon aria-hidden="true" className="size-6" />,
          },
        ]
      : []),
    {
      value: 'tunnel',
      label: t('address.tunnel'),
      hint: t('address.tunnelPick'),
      isRecommended: natDefault,
      sample: <BrandIcon name="cloudflare" className="size-6" />,
    },
  ]
  return (
    <div className="space-y-4">
      <ReachVerdictNote />
      <ChoiceGroup
        label={t('address.method')}
        value={method}
        options={options}
        onChange={setChoice}
        defaultLabel=""
        recommendedLabel={t('address.recommended')}
        className="gap-3"
      />
      {natDefault ? (
        <p className="text-sm text-muted-foreground">{t('address.nat')}</p>
      ) : null}
      {method === 'tunnel' ? (
        <Suspense fallback={<Skeleton className="h-40 w-full rounded-2xl" />}>
          <TunnelPanel />
        </Suspense>
      ) : null}
      {method === 'domain' ? (
        <>
          <AppsDomainField />
          <DashboardAddressField />
          {ownDomain ? <DomainMove key={ownDomain} domain={ownDomain} /> : null}
          {!freeName && !ownDomain ? <EnableHttpsCard compact /> : null}
        </>
      ) : null}
      {method === 'free' ? (
        <>
          <p className="text-base">
            {t('address.freeBody')}{' '}
            <span className="font-mono text-sm wrap-anywhere">{freeName}</span>
          </p>
          <EnableHttpsCard openLink={false} />
          {domain && !ownDomain ? <DomainMove domain={domain} /> : null}
        </>
      ) : null}
      {isLanHost(host) && !isPrivate ? (
        <p className="text-sm text-muted-foreground">
          {t('address.lan', { host })}
        </p>
      ) : null}
      {isPrivate && method !== 'tunnel' ? (
        <InlineDisclosure summary={t('address.tunnelLabel')}>
          <p className="pb-1.5 text-sm text-muted-foreground">
            {t('address.tunnelHint', { port })}
          </p>
          <CodeBlock code={tunnel} label={t('address.tunnelLabel')} />
        </InlineDisclosure>
      ) : null}
    </div>
  )
}

// ref: d0c56bdc981e
