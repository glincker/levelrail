import { Suspense, lazy, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon, KeyGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import {
  GIT_HOSTS,
  gitSettingsPath,
  hostNeedsPublicDomain,
} from '../../lib/gitAccounts'
import { ingressSettingsQueryOptions } from '../../queries/domains'
import { useGitAccounts } from '../../queries/gitAccounts'
import { LoadError } from '../LoadError'
import { BrandTile } from '../BrandLogoBadge'
import { useOnboardingFlow } from './onboardingContext'
import { rise } from './rise'

const ConnectWithTokenDialog = lazy(
  () => import('../gitConnections/ConnectWithTokenDialog'),
)

const BRANDS: Record<(typeof GIT_HOSTS)[number], string> = {
  github: 'github',
  gitlab: 'gitlab',
  bitbucket: 'bitbucket',
  bitbucket_server: 'bitbucket',
  gitea: 'gitea',
  forgejo: 'forgejo',
  azure_devops: 'azure',
}

/** GitStep connects a git host on its own page, which leads back here, or with a token in place. */
export default function GitStep() {
  const { t } = useTranslation(['onboarding', 'settings'])
  const { goTo } = useOnboardingFlow()
  const { accounts, isLoading, isError, readError, refetch } = useGitAccounts()
  const ingress = useQuery(ingressSettingsQueryOptions())
  const [tokenOpen, setTokenOpen] = useState(false)
  const noDomain = ingress.isSuccess && !ingress.data.primary_domain
  return (
    <div className="space-y-4">
      {noDomain ? (
        <div className="flex flex-wrap items-center gap-3 rounded-2xl bg-tone-warning-soft px-4 py-3">
          <p className="min-w-0 flex-1 basis-72 text-sm">{t('git.noDomain')}</p>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => goTo('address')}
          >
            {t('git.toAddress')}
          </Button>
        </div>
      ) : null}
      {readError ? (
        <LoadError
          title={t('git.accountsError')}
          error={readError}
          onRetry={refetch}
        />
      ) : null}
      <ul className="grid gap-2 sm:grid-cols-2">
        {GIT_HOSTS.map((host, i) => {
          const connected = accounts.some(
            (a) => a.provider === host && a.health !== 'not_authorized',
          )
          const name = t(`settings:gitConnectionsHub.hosts.${host}.name`)
          return (
            <li key={host} className={rise(i)}>
              <Link
                to={gitSettingsPath(host)}
                className="glinr-lift flex h-full items-start gap-3 p-3 outline-none"
              >
                <BrandTile name={BRANDS[host]} label={name} />
                <span className="min-w-0 flex-1">
                  <span className="flex flex-wrap items-center gap-2 text-base font-semibold">
                    {name}
                    {connected && !isLoading && !isError ? (
                      <Badge variant="success">
                        {t('settings:gitProviders.rail.connected')}
                      </Badge>
                    ) : null}
                  </span>
                  <span className="block text-sm text-muted-foreground">
                    {noDomain && hostNeedsPublicDomain(host)
                      ? t('git.needsDomain')
                      : t(`settings:gitConnectionsHub.hosts.${host}.asks`)}
                  </span>
                </span>
                <ArrowRightGlassIcon
                  aria-hidden="true"
                  className="size-5 shrink-0 self-center text-muted-foreground"
                />
              </Link>
            </li>
          )
        })}
        <li className={rise(GIT_HOSTS.length)}>
          <button
            type="button"
            onClick={() => setTokenOpen(true)}
            className="glinr-lift flex size-full items-start gap-3 p-3 text-left outline-none"
          >
            <span
              className={cn(
                'flex size-(--glinr-tile-size) shrink-0 items-center justify-center rounded-lg bg-foreground/6',
              )}
            >
              <KeyGlassIcon aria-hidden="true" className="size-6 text-brand" />
            </span>
            <span className="min-w-0">
              <span className="block text-base font-semibold">
                {t('settings:gitConnectionsHub.add.withToken')}
              </span>
              <span className="block text-sm text-muted-foreground">
                {t('settings:gitConnectionsHub.add.withTokenAsks')}
              </span>
            </span>
          </button>
        </li>
      </ul>
      {tokenOpen ? (
        <Suspense fallback={null}>
          <ConnectWithTokenDialog open onOpenChange={setTokenOpen} />
        </Suspense>
      ) : null}
    </div>
  )
}

// ref: f3168e8ba63b
