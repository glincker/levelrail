import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '../../ui/badge'
import { TruncatedText } from '../../ui/TruncatedText'
import type { DatabaseSession } from '../../../queries/databaseSessions'
import { SessionActions } from './SessionActions'
import { sessionAge, sessionOwner } from './sessionText'

export function SessionRow({
  databaseName,
  session,
  mayAct,
}: {
  databaseName: string
  session: DatabaseSession
  mayAct: boolean
}) {
  const { t } = useTranslation('dbActivity')
  return (
    <div className="flex min-w-0 items-start gap-2 text-xs">
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
          <span className="font-mono text-muted-foreground">{session.pid}</span>
          <span className="font-medium break-all">{sessionOwner(session)}</span>
          <span className="text-muted-foreground">
            {session.state} {sessionAge(session)}
          </span>
          {session.rolling_back ? (
            <Badge variant="warning">{t('rollingBack')}</Badge>
          ) : null}
          {session.protected ? (
            <Badge variant="info">{t(`protected.${session.protected}`)}</Badge>
          ) : null}
          {session.protected === 'backup' ? (
            <Link
              to="/databases/$name/overview"
              params={{ name: databaseName }}
              className="underline underline-offset-2"
            >
              {t('viewBackups')}
            </Link>
          ) : null}
        </div>
        {session.statement ? (
          <TruncatedText
            text={session.statement}
            className="font-mono text-muted-foreground"
          />
        ) : null}
      </div>
      <SessionActions
        databaseName={databaseName}
        session={session}
        mayAct={mayAct}
      />
    </div>
  )
}

// ref: a3f36463169a
