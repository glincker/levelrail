import { createFileRoute } from '@tanstack/react-router'
import { lazy, Suspense } from 'react'
import { useQuery } from '@tanstack/react-query'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { tokenListQueryOptions } from '../../queries/tokens'
import { RevokedTokensCard } from '../../components/RevokedTokensCard'
import {
  rootTokensQueryOptions,
  tokenCountsQueryOptions,
} from '../../queries/tokenList'
import { CreateTokenDialog } from '../../components/CreateTokenDialog'
import { useBrand } from '../../hooks/useBrand'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Badge } from '@/components/ui/badge'
import { InfoTip } from '@/components/ui/info-tip'
import { useTokenExpiryPolicy } from '../../hooks/useTokenExpiryPolicy'
import { TokensNotices } from '../../components/tokens/TokensNotices'
import { useTranslation } from 'react-i18next'
import { SettingsPageTitle } from '../../components/settings/SettingsPageTitle'
import type { StatusFilter } from '../../components/tokens/TokensToolbar'

const TokensExplorer = lazy(() =>
  import('../../components/tokens/TokensExplorer').then((m) => ({
    default: m.TokensExplorer,
  })),
)

import { parseTokensSearch, type TokensSearch } from '../../lib/tokensSearch'

// Account-level, so it lives under routes/settings/. The loader primes
// the cache; the component only reads it.
export const Route = createFileRoute('/settings/tokens')({
  validateSearch: (search: Record<string, unknown>): TokensSearch =>
    parseTokensSearch(search),
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(tokenCountsQueryOptions({})),
  component: TokensPage,
  pendingComponent: TokensPending,
})

function TokensPage() {
  const { t } = useTranslation('settings')
  const brand = useBrand()
  const policy = useTokenExpiryPolicy()
  const { t: te } = useTranslation('tokenExpiry')
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  const status = search.status ?? 'active'
  const setView = (patch: TokensSearch) => {
    void navigate({
      search: (prev) => parseTokensSearch({ ...prev, ...patch }),
      replace: true,
    })
  }
  const setStatus = (next: StatusFilter) => {
    setView({ status: next })
  }
  const counts = useQuery(tokenCountsQueryOptions({})).data?.counts
  const longLivedRoot = useQuery(rootTokensQueryOptions()).data ?? 0
  const active = counts?.active ?? 0
  const tokens = useQuery(tokenListQueryOptions()).data
  // The empty state carries the create action when no token exists at all.
  const noTokens = useQuery(tokenCountsQueryOptions({})).data?.total === 0

  return (
    <PageTemplate
      icon={<KeyGlassIcon size="1.4em" />}
      title={t('tokensPage.title')}
      description={t('tokensPage.description')}
      helpPath="/api-reference"
      helpLabel={t('tokensPage.help')}
      status={
        <span className="flex items-center gap-1.5">
          <Badge variant={active > 0 ? 'success' : 'muted'}>
            {t('tokensPage.activeCount', { count: active })}
          </Badge>
          {policy.windows && policy.grace ? (
            <InfoTip label={t('tokensPage.title')}>
              <p>
                {te('policy', { windows: policy.windows, grace: policy.grace })}
              </p>
              {brand.DocsURL ? (
                <a
                  href={brand.DocsURL}
                  target="_blank"
                  rel="noreferrer"
                  className="text-primary underline underline-offset-4 hover:no-underline"
                >
                  {t('tokensPage.docsLink')}
                </a>
              ) : null}
            </InfoTip>
          ) : null}
        </span>
      }
      actions={noTokens ? undefined : <CreateTokenDialog />}
      banners={
        <TokensNotices
          expiringSoon={counts?.expiring ?? 0}
          soonDays={policy.soonDays}
          longLivedRoot={longLivedRoot}
          onReviewExpiring={() => {
            setStatus('expiring')
          }}
        />
      }
    >
      <Suspense fallback={<TableSkeleton columnCount={6} />}>
        <TokensExplorer
          status={status}
          onStatus={setStatus}
          initial={search}
          onView={setView}
        />
      </Suspense>
      {tokens ? <RevokedTokensCard tokens={tokens} /> : null}
    </PageTemplate>
  )
}

// Route-level fallback for the loader's pending phase.
function TokensPending() {
  return (
    <div className="space-y-6">
      <SettingsPageTitle id="tokens" />
      <TableSkeleton columnCount={6} />
    </div>
  )
}
