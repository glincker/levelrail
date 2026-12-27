import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BotGlassIcon } from '@thesvg/ui-react'
import { useTokenExpiryPolicy } from '../../hooks/useTokenExpiryPolicy'
import { tokenExpiry } from '../../lib/tokenExpiry'
import { TokenExpiryCell } from '../tokens/TokenExpiryCell'
import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { RelativeTime } from '../kit'
import { EmptyState } from '../ui/empty-state'
import { RevokeTokenDialog } from '../RevokeTokenDialog'
import { CreateAgentTokenDialog } from './CreateAgentTokenDialog'
import {
  TOKEN_ABILITY_BADGE_VARIANT,
  type TokenResource,
} from '../../types/token'

function useAgentTokenColumns(): ResponsiveColumn<TokenResource>[] {
  const { t } = useTranslation('agentIdentities')
  const { soonDays } = useTokenExpiryPolicy()
  const [now] = useState(() => Date.now())
  return [
    {
      id: 'agent',
      header: t('tokensCard.agent'),
      primary: true,
      cell: (token) => (
        <span className="font-medium text-foreground">{token.agent?.name}</span>
      ),
    },
    {
      id: 'token',
      header: t('tokensCard.token'),
      priority: 2,
      cell: (token) => (
        <span className="text-muted-foreground">{token.name}</span>
      ),
    },
    {
      id: 'abilities',
      header: t('tokensCard.abilities'),
      priority: 2,
      cell: (token) => (
        <div className="flex flex-wrap gap-1">
          {token.abilities.map((a) => (
            <Badge key={a} variant={TOKEN_ABILITY_BADGE_VARIANT[a]}>
              {a}
            </Badge>
          ))}
        </div>
      ),
    },
    {
      id: 'lastUsed',
      header: t('tokensCard.lastUsed'),
      priority: 3,
      cell: (token) => (
        <span className="text-muted-foreground">
          {token.last_used_at ? (
            <RelativeTime at={token.last_used_at} live />
          ) : (
            t('tokensCard.never')
          )}
        </span>
      ),
    },
    {
      id: 'expires',
      header: t('row.expires'),
      cell: (token) => (
        <TokenExpiryCell token={token} now={now} soonDays={soonDays} />
      ),
    },
    {
      id: 'status',
      header: t('tokensCard.status'),
      cell: (token) =>
        token.revoked_at ? (
          <Badge variant="destructive">{t('status.revoked')}</Badge>
        ) : tokenExpiry(token.expires_at, now, soonDays).state === 'expired' ? (
          <Badge variant="warning">{t('status.expired')}</Badge>
        ) : (
          <Badge variant="muted">{t('status.active')}</Badge>
        ),
    },
  ]
}

export function AgentTokensCard({
  tokens,
  embedded = false,
}: {
  tokens: TokenResource[]
  /** Drops the card chrome, header and create button; the section header carries the button. */
  embedded?: boolean
}) {
  const { t } = useTranslation('common')
  const { t: ta } = useTranslation('agentIdentities')
  const columns = useAgentTokenColumns()
  const agentTokens = tokens.filter((tok) => tok.agent)
  const content = (
    <>
      {agentTokens.length === 0 ? (
        <EmptyState
          className="gap-2 border-0 bg-transparent py-4"
          icon={<BotGlassIcon size="1.4em" />}
          title={ta('tokensCard.emptyTitle')}
          description={ta('tokensCard.emptyBody')}
          action={<CreateAgentTokenDialog />}
        />
      ) : (
        <ResponsiveTable
          rows={agentTokens}
          columns={columns}
          getRowId={(token) => token.id}
          ariaLabel={t('tableLabels.agentTokens')}
          flush
          getRowProps={(token) => ({
            className: token.revoked_at ? 'opacity-60' : undefined,
          })}
          renderActions={(token) =>
            token.revoked_at ? null : <RevokeTokenDialog token={token} />
          }
        />
      )}
    </>
  )
  if (embedded) {
    return <div className="space-y-3 px-4 py-3">{content}</div>
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{ta('tokensCard.title')}</CardTitle>
        <CardDescription>{ta('tokensCard.description')}</CardDescription>
        <CardAction>
          <CreateAgentTokenDialog />
        </CardAction>
      </CardHeader>
      <CardContent className="px-0">{content}</CardContent>
    </Card>
  )
}
