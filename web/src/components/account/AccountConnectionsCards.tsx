import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { brandKeyFor, PROVIDER_NAMES } from '@/lib/oauthProviders'
import { myAccessQueryOptions } from '../../queries/myAccess'
import { publicOAuthProvidersQueryOptions } from '../../queries/oauth'
import { BrandIcon, isBrandIconName } from '../BrandIcon'
import { CardError, CardLoading, SecurityRow } from './AccountCardStates'
import { UnlinkProviderButton } from './UnlinkProviderButton'

// The providers people look for first; only those this server knows are shown.
const FEATURED_PROVIDERS = ['google', 'github', 'microsoft', 'gitlab']

function ProviderMark({ provider }: { provider: string }) {
  const brand = brandKeyFor(provider)
  return isBrandIconName(brand) ? (
    <BrandIcon name={brand} className="size-4" />
  ) : (
    <GlobeGlassIcon size="1.4em" />
  )
}

export function LinkedProvidersRow() {
  const { t } = useTranslation('settings')
  const accessQ = useQuery(myAccessQueryOptions())
  const providersQ = useQuery(publicOAuthProvidersQueryOptions())
  const access = accessQ.data
  const providers = providersQ.data
  const linked = new Set(access?.linked_providers ?? [])
  const enabled = (providers ?? []).filter((p) => p.enabled)
  const featured = FEATURED_PROVIDERS.filter((id) =>
    providers?.some((p) => p.provider === id),
  )
  return (
    <SecurityRow
      icon={<GlobeGlassIcon />}
      title={t('accountPage.signIn.sso')}
      on={access && providers ? linked.size > 0 : undefined}
      info={t('accountPage.providers.description')}
      hint={
        access && providers && enabled.length === 0 ? (
          <span className="flex flex-wrap items-center gap-x-2 gap-y-1.5">
            {t('accountPage.providers.none')}
            <span className="flex gap-1">
              {featured.map((id) => (
                <span
                  key={id}
                  role="img"
                  aria-label={PROVIDER_NAMES[id]}
                  className="flex size-6 items-center justify-center rounded-inner border border-border bg-background text-foreground"
                >
                  <ProviderMark provider={id} />
                </span>
              ))}
            </span>
          </span>
        ) : undefined
      }
      actions={
        access && providers && enabled.length === 0 ? (
          <Link
            to="/settings/oauth"
            className={cn(buttonVariants({ variant: 'tinted', size: 'sm' }))}
            aria-label={t('accountPage.signIn.setUpLabel', {
              name: t('accountPage.signIn.sso'),
            })}
          >
            {t('accountPage.signIn.setUp')}
          </Link>
        ) : null
      }
    >
      {accessQ.isPending || providersQ.isPending ? <CardLoading /> : null}
      {accessQ.isError || providersQ.isError ? (
        <CardError
          retrying={accessQ.isFetching || providersQ.isFetching}
          onRetry={() => {
            void accessQ.refetch()
            void providersQ.refetch()
          }}
        />
      ) : null}
      {access && providers && enabled.length > 0 ? (
        <ul className="divide-y divide-border text-sm sm:pl-13">
          {enabled.map((p) => (
            <li key={p.provider} className="flex items-center gap-3 py-2">
              <span
                aria-hidden="true"
                className="flex size-7 shrink-0 items-center justify-center rounded-inner border border-border bg-background text-foreground"
              >
                <ProviderMark provider={p.provider} />
              </span>
              <span className="min-w-0 flex-1 font-medium break-words">
                {p.display_name || PROVIDER_NAMES[p.provider] || p.provider}
              </span>
              {linked.has(p.provider) ? (
                <>
                  <Badge variant="success">
                    {t('accountPage.providers.linked')}
                  </Badge>
                  <UnlinkProviderButton
                    provider={p.provider}
                    label={
                      p.display_name || PROVIDER_NAMES[p.provider] || p.provider
                    }
                  />
                </>
              ) : (
                <a
                  className={buttonVariants({
                    variant: 'tinted',
                    size: 'sm',
                  })}
                  href={`/api/v1/auth/oauth/${encodeURIComponent(p.provider)}/link/start`}
                >
                  {t('accountPage.providers.link')}
                </a>
              )}
            </li>
          ))}
        </ul>
      ) : null}
    </SecurityRow>
  )
}
