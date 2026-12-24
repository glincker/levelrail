import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { BrandTile } from '../BrandLogoBadge'
import {
  GIT_HOSTS,
  gitSettingsPath,
  type GitAccount,
} from '../../lib/gitAccounts'

const HOST_BRAND: Record<(typeof GIT_HOSTS)[number], string> = {
  github: 'github',
  gitlab: 'gitlab',
  bitbucket: 'bitbucket',
  bitbucket_server: 'bitbucket',
  gitea: 'gitea',
  forgejo: 'forgejo',
  azure_devops: 'azure-devops',
}

/** Every Git host with its connection state; each opens that host's own page. */
export function GitProviderStrip({
  accounts,
  stateKnown,
}: Readonly<{ accounts: readonly GitAccount[]; stateKnown: boolean }>) {
  const { t } = useTranslation('settings')
  return (
    <ul
      aria-label={t('nav.items.git-connections.title')}
      className="grid grid-cols-[repeat(auto-fill,minmax(15rem,1fr))] gap-2"
    >
      {GIT_HOSTS.map((host) => {
        const mine = accounts.filter((a) => a.provider === host)
        const connected = mine.some((a) => a.health !== 'not_authorized')
        const name = t(`gitConnectionsHub.hosts.${host}.name`)
        return (
          <li key={host}>
            <Link
              to={gitSettingsPath(host)}
              className="flex min-h-12 items-center gap-2 rounded-lg border border-border bg-card px-2 py-1.5 text-sm font-medium outline-none hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring"
            >
              <BrandTile name={HOST_BRAND[host]} label={name} size="sm" />
              <span className="min-w-0 flex-1">{name}</span>
              {stateKnown ? (
                <Badge variant={connected ? 'success' : 'muted'}>
                  {connected
                    ? t('gitProviders.rail.connected')
                    : t('gitProviders.rail.notConnected')}
                </Badge>
              ) : null}
            </Link>
          </li>
        )
      })}
    </ul>
  )
}
