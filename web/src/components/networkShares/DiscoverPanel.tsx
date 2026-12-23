import { useTranslation } from 'react-i18next'
import {
  SearchGlassIcon,
  ServerGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { AddNodeWizard } from '../AddNodeWizard'
import { BetaBadge } from '../BetaBadge'
import { BrandTile } from '../BrandLogoBadge'
import { CreateNetworkShareDialog } from '../CreateNetworkShareDialog'
import { useDiscoverHosts, useDiscoverPlan } from '../../queries/networkShares'
import type {
  DiscoveredHost,
  DiscoveredService,
  NetworkShareProtocol,
} from '../../types/networkShare'
import { kebab } from './logic'
import { TruncatedText } from '@/components/ui/TruncatedText'

// Order is preference: the first share protocol a host serves is prefilled.
const SERVICES: Record<
  DiscoveredService,
  { label: string; share?: NetworkShareProtocol }
> = {
  nfs: { label: 'NFS', share: 'nfs' },
  smb: { label: 'SMB', share: 'cifs' },
  ssh: { label: 'SSH' },
  'docker-api': { label: 'Docker API :2375' },
  'docker-tls': { label: 'Docker TLS :2376' },
}

const VENDORS: Record<string, string> = {
  synology: 'Synology',
  truenas: 'TrueNAS',
  unraid: 'Unraid',
  qnap: 'QNAP',
  docker: 'Docker',
}

export function DiscoverPanel() {
  const { t } = useTranslation('settings')
  const plan = useDiscoverPlan()
  const scan = useDiscoverHosts()
  const result = scan.data
  const limited = result?.message ?? plan.data?.message
  const subnets = plan.data?.subnets ?? []
  return (
    <section
      aria-labelledby="discover-title"
      className="flex min-w-0 flex-col gap-3 rounded-lg border p-4"
    >
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-3">
        <div className="min-w-0">
          <h2 id="discover-title" className="text-sm font-medium">
            {t('networkSharesPage.discover.title')}{' '}
            <BetaBadge hint={t('networkSharesPage.discover.betaHint')} />
          </h2>
          <p className="text-xs break-words text-muted-foreground">
            {subnets.length > 0
              ? t('networkSharesPage.discover.scope', {
                  subnets: subnets.join(', '),
                })
              : t('networkSharesPage.discover.description')}
          </p>
        </div>
        <Button
          type="button"
          variant="outline"
          disabled={scan.isPending || Boolean(limited)}
          onClick={() => {
            scan.mutate()
          }}
        >
          <SearchGlassIcon size="1.4em" aria-hidden="true" />
          {t(
            scan.isPending
              ? 'networkSharesPage.discover.scanning'
              : 'networkSharesPage.discover.find',
          )}
        </Button>
      </div>
      {limited ? (
        <p className="text-sm text-muted-foreground">{limited}</p>
      ) : null}
      {scan.isError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon size="1.7em" aria-hidden="true" />
          <AlertDescription>{scan.error.message}</AlertDescription>
        </Alert>
      ) : null}
      <div aria-live="polite" className="min-w-0">
        {result && !result.limited_reason ? (
          <>
            {result.truncated || result.incomplete ? (
              <p className="mb-2 text-xs text-muted-foreground">
                {t('networkSharesPage.discover.partial')}
              </p>
            ) : null}
            {result.hosts.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t('networkSharesPage.discover.none')}
              </p>
            ) : (
              <ul className="divide-y">
                {result.hosts.map((host) => (
                  <HostRow key={host.ip} host={host} />
                ))}
              </ul>
            )}
          </>
        ) : null}
      </div>
    </section>
  )
}

function HostRow({ host }: Readonly<{ host: DiscoveredHost }>) {
  const { t } = useTranslation('settings')
  const title = host.name || host.ip
  const share = Object.entries(SERVICES).find(
    ([id, s]) => s.share && host.services.includes(id as DiscoveredService),
  )?.[1].share
  const ssh = host.services.includes('ssh')
  return (
    <li className="flex min-w-0 flex-wrap items-center gap-3 py-2">
      {host.vendor ? (
        <BrandTile
          name={host.vendor}
          label={VENDORS[host.vendor] ?? host.vendor}
          size="sm"
          labelled
        />
      ) : (
        <ServerGlassIcon className="size-8" aria-hidden="true" />
      )}
      <div className="min-w-0 flex-1">
        <TruncatedText
          as="p"
          text={title}
          className="truncate text-sm font-medium"
        />
        <TruncatedText
          as="p"
          text={[host.ip, ...host.services.map((s) => SERVICES[s].label)].join(
            ' · ',
          )}
          className="truncate font-mono text-xs text-muted-foreground"
        />
        {host.services.includes('docker-api') ? (
          <p className="flex items-start gap-1 text-xs text-tone-warning">
            <TriangleAlertGlassIcon className="size-4" aria-hidden="true" />
            {t('networkSharesPage.discover.openDocker')}
          </p>
        ) : null}
        {ssh && !share ? (
          <p className="text-xs text-muted-foreground">
            {t('networkSharesPage.discover.sshOnly')}
          </p>
        ) : null}
      </div>
      <div className="flex flex-wrap gap-2">
        {share ? (
          <CreateNetworkShareDialog
            triggerLabel={t('networkSharesPage.discover.addShare')}
            prefill={{ protocol: share, host: host.ip }}
          />
        ) : null}
        {ssh ? (
          <AddNodeWizard
            triggerLabel={t('networkSharesPage.discover.addNode')}
            sshHost={host.ip}
            sshName={kebab(host.name?.split('.')[0] ?? '')}
          />
        ) : null}
      </div>
    </li>
  )
}

// ref: 5c218508a962
