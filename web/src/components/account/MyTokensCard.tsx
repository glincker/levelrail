import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import {
  Card,
  CardAction,
  CardContent,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { buttonVariants } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { InfoTip } from '@/components/ui/info-tip'
import { InlineDisclosure } from '@/components/ui/inline-disclosure'
import { CreateTokenDialog } from '../CreateTokenDialog'
import { CardError, CardLoading } from './AccountCardStates'
import { MyTokenRow } from './MyTokenRow'
import { useTokenExpiryPolicy } from '../../hooks/useTokenExpiryPolicy'
import { tokenListQueryOptions } from '../../queries/tokens'
import type { TokenResource } from '../../types/token'

// The rest are one click away on the tokens page, which virtualizes.
const VISIBLE_TOKENS = 5

export function MyTokensCard() {
  const { t } = useTranslation('settings')
  const { t: tr } = useTranslation('accountRecovery')
  const { data, isPending, isError, isFetching, refetch } = useQuery(
    tokenListQueryOptions(),
  )
  const active = (data ?? []).filter((tok) => !tok.revoked_at)
  const real = active.filter((tok) => !tok.dev_fixture)
  const fixtures = active.filter((tok) => tok.dev_fixture)
  return (
    <Card id="tokens" className="scroll-mt-24">
      <CardHeader className="items-center">
        <CardTitle className="flex items-center gap-2">
          {t('accountPage.tokens.title')}
          <InfoTip label={t('accountPage.tokens.title')}>
            {t('accountPage.tokens.description')}
          </InfoTip>
        </CardTitle>
        {real.length > 0 ? (
          <CardAction className="self-center">
            <CreateTokenDialog />
          </CardAction>
        ) : null}
      </CardHeader>
      <CardContent className="space-y-4">
        {isPending ? <CardLoading rows={3} /> : null}
        {isError ? (
          <CardError
            retrying={isFetching}
            onRetry={() => {
              void refetch()
            }}
          />
        ) : null}
        {data && real.length === 0 ? (
          <EmptyState
            compact
            icon={<KeyGlassIcon className="size-6" />}
            title={t('accountPage.tokens.emptyTitle')}
            description={t('accountPage.tokens.emptyBody')}
            action={<CreateTokenDialog />}
          />
        ) : null}
        {real.length > 0 ? (
          <TokenRows tokens={real.slice(0, VISIBLE_TOKENS)} />
        ) : null}
        {real.length > VISIBLE_TOKENS ? (
          <p className="text-xs text-muted-foreground">
            {tr('accountGaps.moreTokens', {
              count: real.length - VISIBLE_TOKENS,
            })}
          </p>
        ) : null}
        {fixtures.length > 0 ? (
          <InlineDisclosure
            summary={
              <>
                {t('tokens.devFixtureGroup')} (
                {t('tokens.devFixtureGroupCount', { count: fixtures.length })})
              </>
            }
          >
            <p className="pb-3 text-xs text-muted-foreground">
              {t('tokens.devFixtureGroupBody')}
            </p>
            <TokenRows tokens={fixtures} />
          </InlineDisclosure>
        ) : null}
        {data ? (
          <Link
            to="/settings/tokens"
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            {t('accountPage.tokens.manage')}
          </Link>
        ) : null}
      </CardContent>
    </Card>
  )
}

function TokenRows({ tokens }: { tokens: TokenResource[] }) {
  const policy = useTokenExpiryPolicy()
  const [now] = useState(() => Date.now())
  return (
    <ul className="divide-y divide-border">
      {tokens.map((token) => (
        <MyTokenRow key={token.id} token={token} now={now} policy={policy} />
      ))}
    </ul>
  )
}
