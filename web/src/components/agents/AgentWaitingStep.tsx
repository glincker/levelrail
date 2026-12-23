import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon } from '@thesvg/ui-react'
import {
  APP_POLL_BUDGET_MS,
  APP_POLL_INTERVAL_MS,
  pollInterval,
} from '../../lib/firstApp'
import { tokenListQueryOptions } from '../../queries/tokens'
import type { CreateTokenResponse } from '../../types/token'
import { RelativeTime } from '../kit'
import { RevokeTokenDialog } from '../RevokeTokenDialog'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'

export interface IssuedAgentToken {
  created: CreateTokenResponse
  at: number
}

function Waiting({ issued }: Readonly<{ issued: IssuedAgentToken }>) {
  const { t } = useTranslation('settings')
  const { data } = useQuery({
    ...tokenListQueryOptions(),
    refetchInterval: (query) => {
      const found = query.state.data?.find(
        (tok) => tok.id === issued.created.id,
      )
      return pollInterval(
        Boolean(found?.last_used_at || found?.revoked_at),
        issued.at,
        Date.now(),
        APP_POLL_INTERVAL_MS,
        APP_POLL_BUDGET_MS,
      )
    },
  })
  const token = data?.find((tok) => tok.id === issued.created.id)
  if (token?.revoked_at) {
    return <p role="status">{t('agentsPage.connector.revoked')}</p>
  }
  const used = token?.last_used_at
  return (
    <div className="flex flex-wrap items-center gap-3 text-sm">
      <p role="status" className="flex min-w-0 flex-1 items-center gap-2">
        {used ? (
          <>
            <CircleCheckGlassIcon
              aria-hidden="true"
              className="size-5 shrink-0 text-tone-success"
            />
            <span>
              {t('agentsPage.connector.seen')} <RelativeTime at={used} live />
            </span>
          </>
        ) : (
          <>
            <LevelrailLoader
              size="row"
              className="shrink-0 text-muted-foreground"
              decorative
            />
            {t('agentsPage.connector.waiting')}
          </>
        )}
      </p>
      {token ? <RevokeTokenDialog token={token} /> : null}
    </div>
  )
}

export function AgentWaitingStep({
  issued,
}: Readonly<{ issued: IssuedAgentToken | null }>) {
  const { t } = useTranslation('settings')
  if (!issued) {
    return (
      <p className="text-sm text-muted-foreground">
        {t('agentsPage.connector.createFirst')}
      </p>
    )
  }
  return <Waiting issued={issued} />
}

// ref: 1901f7e873c2
