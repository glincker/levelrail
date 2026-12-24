import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ClockGlassIcon,
  KeyGlassIcon,
  MonitorGlassIcon,
} from '@thesvg/ui-react'
import { HeroStat, HeroStats } from '@/components/ui/page-hero'
import { Skeleton } from '@/components/ui/skeleton'
import { RelativeTime } from '../kit/RelativeTime'
import { useSession } from '../../queries/security'
import { securitySessionsQueryOptions } from '../../queries/securityCenter'
import { tokenListQueryOptions } from '../../queries/tokens'

/** Key numbers of the account, each one a jump to the place that manages it. */
export function AccountFacts() {
  const { t } = useTranslation('settings')
  const { data: session } = useSession()
  const sessions = useQuery(securitySessionsQueryOptions(''))
  const tokens = useQuery(tokenListQueryOptions())
  const loading = <Skeleton className="h-6 w-8" />
  const activeTokens = tokens.data?.filter(
    (tok) => !tok.revoked_at && !tok.dev_fixture,
  )

  return (
    <HeroStats label={t('accountPage.facts.label')}>
      {/* A failed count is left out here; its card below shows the error and retry. */}
      {sessions.isError ? null : (
        <HeroStat
          icon={<MonitorGlassIcon />}
          label={t('accountPage.facts.sessions')}
          value={sessions.data ? sessions.data.sessions.length : loading}
          render={(props) => <a href="#sessions" {...props} />}
        />
      )}
      {tokens.isError ? null : (
        <HeroStat
          icon={<KeyGlassIcon />}
          label={t('accountPage.facts.tokens')}
          value={activeTokens ? activeTokens.length : loading}
          render={(props) => <a href="#tokens" {...props} />}
        />
      )}
      <HeroStat
        icon={<ClockGlassIcon />}
        label={t('securityPage.rail.until')}
        value={<RelativeTime at={session.expires_at} live />}
        render={(props) => <Link to="/settings/session-policy" {...props} />}
      />
    </HeroStats>
  )
}
