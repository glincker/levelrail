import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { LoadError } from '@/components/LoadError'
import { isHiddenLoadError } from '../../lib/apiError'
import { RelativeTime } from '../kit/RelativeTime'
import { useAgentSignInRequests } from '../../queries/agentSignIn'

/** Waiting AI agent sign-ins. Hidden when the feature is off or the viewer may not approve. */
export function AgentSignInRequestsCard({
  embedded = false,
}: {
  /** Drops the card chrome and header when a settings section supplies them. */
  embedded?: boolean
}) {
  const { t } = useTranslation('agentIdentities')
  const { data, error, refetch } = useAgentSignInRequests()
  if (!data && error && !isHiddenLoadError(error)) {
    const failure = <LoadError error={error} onRetry={() => void refetch()} />
    return embedded ? <div className="px-4 py-3">{failure}</div> : failure
  }
  if (!data || data.length === 0) return null
  const body = (
    <>
      <ul className="divide-y">
        {data.map((r) => (
          <li
            key={r.id}
            className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 text-sm"
          >
            <span className="font-medium break-all">{r.name}</span>
            <Badge variant="muted">
              {t(`client.${r.client_kind}`, { defaultValue: r.client_kind })}
            </Badge>
            <span className="text-muted-foreground">{r.requester_ip}</span>
            <span className="text-muted-foreground">
              <RelativeTime at={r.created_at} />
            </span>
            <span className="text-muted-foreground">
              {t('signIn.codeExpires')} <RelativeTime at={r.expires_at} live />
            </span>
            {r.ip_mismatch ? (
              <Badge variant="warning">{t('signIn.otherNetworkShort')}</Badge>
            ) : null}
          </li>
        ))}
      </ul>
      <Link
        to="/agent-sign-in"
        className="mt-3 inline-block text-sm underline underline-offset-2"
      >
        {t('signIn.enterCode')}
      </Link>
    </>
  )
  if (embedded) return <div className="px-4 py-3">{body}</div>
  return (
    <Card>
      <CardHeader>
        <CardTitle>
          {t('signIn.waitingTitle', { count: data.length })}
        </CardTitle>
        <CardDescription>{t('signIn.waitingDescription')}</CardDescription>
      </CardHeader>
      <CardContent>{body}</CardContent>
    </Card>
  )
}

// ref: 65a0801d66dc
