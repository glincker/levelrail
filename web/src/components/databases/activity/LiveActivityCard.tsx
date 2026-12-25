import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/apiError'
import { Button } from '../../ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '../../ui/card'
import { Skeleton } from '../../ui/skeleton'
import {
  useDatabaseSessions,
  useSessionsDiagnosis,
  type SessionsDiagnosis,
} from '../../../queries/databaseSessions'
import { BlockingTree } from './BlockingTree'
import { SessionRow } from './SessionRow'
import { TimeoutGuard } from './TimeoutGuard'
import { sessionAge, sessionOwner } from './sessionText'

const PAGE = 25
const SESSION_ENGINES = ['postgres', 'mysql', 'mariadb']

export default function LiveActivityCard({
  databaseName,
  engine,
}: {
  databaseName: string
  engine: string
}) {
  const { t } = useTranslation('dbActivity')
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {SESSION_ENGINES.includes(engine) ? (
          <Activity databaseName={databaseName} />
        ) : (
          <p className="text-sm text-muted-foreground">{t('unsupported')}</p>
        )}
      </CardContent>
    </Card>
  )
}

// An unknown blocking state still says what was seen.
function diagnosisLines(d: SessionsDiagnosis['diagnosis']) {
  if (d.status === 'clear') return []
  if (d.status !== 'unknown') return [d.status]
  return [
    'unknown' as const,
    ...(d.root ? (['idle_transaction'] as const) : []),
    ...(d.connections_high ? (['connections'] as const) : []),
  ]
}

function Activity({ databaseName }: { databaseName: string }) {
  const { t } = useTranslation('dbActivity')
  const { data, error, isLoading } = useDatabaseSessions(databaseName)
  const { data: diag, error: diagError } = useSessionsDiagnosis(
    databaseName,
    data?.poll_seconds ?? 0,
  )
  const [limit, setLimit] = useState(PAGE)

  if (isLoading) return <Skeleton className="h-16 w-full" />
  const failed = error ?? diagError
  const failure = failed ? (
    <p className="text-sm text-muted-foreground" role="alert">
      {failed instanceof ApiError && failed.status === 403
        ? t('noAccess')
        : t('error', { message: failed.message })}
    </p>
  ) : null
  if (!data) return failure

  const sessions = data.sessions ?? []
  const byId = new Map(sessions.map((s) => [s.pid, s]))
  const tree = data.tree ?? []
  const byApp = (data.by_app ?? []).slice(0, 8)
  const blindSpots = data.access.blind_spots ?? []
  const missing = data.access.missing_grants ?? []
  const d = diag?.diagnosis
  const root = d?.root

  return (
    <>
      {failure}
      {d
        ? diagnosisLines(d).map((line) => (
            <p key={line} className="text-sm font-medium" role="status">
              {t(`diagnosis.${line}`, {
                pid: root?.pid ?? '?',
                app:
                  root && line !== 'connections'
                    ? sessionOwner(root)
                    : (d.top_app ?? '?'),
                age: root ? sessionAge(root) : '',
                count: d.waiting,
                percent: d.used_percent,
                connections: d.top_app_connections,
              })}
            </p>
          ))
        : null}
      {diag?.pooler_suggested ? (
        <p className="text-xs text-muted-foreground">{t('poolerHint')}</p>
      ) : null}
      {diag?.may_act ? (
        <TimeoutGuard
          databaseName={databaseName}
          timeouts={
            d && d.status !== 'clear' && d.status !== 'unknown'
              ? (diag.timeouts ?? [])
              : []
          }
          otherStaged={diag.other_changes_staged}
        />
      ) : null}
      {blindSpots.map((b) => (
        <p key={b.locks} className="text-xs break-words text-muted-foreground">
          {t(`blindSpot.${b.locks}`, { cause: t(`cause.${b.cause}`) })}
          {b.detail ? ` (${b.detail})` : null}
        </p>
      ))}
      {missing.length > 0 ? (
        <p className="text-xs break-all text-muted-foreground">
          {t('missingGrants', { grants: missing.join(', ') })}
        </p>
      ) : null}
      {tree.length > 0 ? (
        <section aria-label={t('blocking')} className="space-y-2">
          <h3 className="text-sm font-medium">{t('blocking')}</h3>
          <BlockingTree
            databaseName={databaseName}
            nodes={tree}
            sessions={byId}
            mayAct={data.may_act}
          />
        </section>
      ) : null}
      <section aria-label={t('sessions')} className="space-y-2">
        <h3 className="text-sm font-medium">
          {t('connections', {
            used: data.used_connections,
            max: data.max_connections,
          })}
        </h3>
        {sessions.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('empty')}</p>
        ) : null}
        <ul className="divide-y divide-border">
          {sessions.slice(0, limit).map((s) => (
            <li key={s.pid} className="py-1.5">
              <SessionRow
                databaseName={databaseName}
                session={s}
                mayAct={data.may_act}
              />
            </li>
          ))}
        </ul>
        {sessions.length > limit ? (
          <Button
            type="button"
            size="xs"
            variant="ghost"
            onClick={() => {
              setLimit(limit + PAGE)
            }}
          >
            {t('showMore')}
          </Button>
        ) : null}
        {data.truncated ? (
          <p className="text-xs text-muted-foreground">{t('truncated')}</p>
        ) : null}
      </section>
      {byApp.length > 0 ? (
        <ul className="space-y-1" aria-label={t('byApp')}>
          {byApp.map((a) => (
            <li
              key={a.app}
              className="grid grid-cols-[minmax(0,10rem)_1fr_auto] items-center gap-2 text-xs"
            >
              <span className="break-all">{a.app}</span>
              <progress
                className="h-1.5 w-full accent-primary"
                value={a.connections}
                max={Math.max(data.used_connections, a.connections)}
                aria-label={a.app}
              />
              <span className="tabular-nums">{a.connections}</span>
            </li>
          ))}
        </ul>
      ) : null}
    </>
  )
}

// ref: 722f2dfe65a5
