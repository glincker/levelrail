import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { myAccessQueryOptions } from '../../queries/myAccess'
import { publicOAuthProvidersQueryOptions } from '../../queries/oauth'
import { CardError, CardLoading, SecurityRow } from './AccountCardStates'
import { UnlinkProviderButton } from './UnlinkProviderButton'

export function LinkedProvidersRow() {
  const { t } = useTranslation('settings')
  const accessQ = useQuery(myAccessQueryOptions())
  const providersQ = useQuery(publicOAuthProvidersQueryOptions())
  const access = accessQ.data
  const providers = providersQ.data
  const linked = new Set(access?.linked_providers ?? [])
  const enabled = (providers ?? []).filter((p) => p.enabled)
  return (
    <SecurityRow
      icon={<GlobeGlassIcon />}
      title={t('accountPage.signIn.sso')}
      info={t('accountPage.providers.description')}
      hint={
        access && providers && enabled.length === 0
          ? t('accountPage.providers.none')
          : undefined
      }
      actions={
        access && providers && enabled.length === 0 ? (
          <Link
            to="/settings/oauth"
            className={cn(buttonVariants({ variant: 'outline', size: 'sm' }))}
          >
            {t('accountPage.providers.configure')}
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
        <ul className="divide-y divide-border text-sm sm:pl-12">
          {enabled.map((p) => (
            <li key={p.provider} className="flex items-center gap-3 py-2">
              <span className="flex-1 font-medium">
                {p.display_name || p.provider}
              </span>
              {linked.has(p.provider) ? (
                <>
                  <Badge variant="success">
                    {t('accountPage.providers.linked')}
                  </Badge>
                  <UnlinkProviderButton
                    provider={p.provider}
                    label={p.display_name || p.provider}
                  />
                </>
              ) : (
                <a
                  className={buttonVariants({
                    variant: 'outline',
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
