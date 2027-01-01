import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/LoadError'
import { ExportCsvButton } from '@/components/export/ExportCsvButton'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  TEAM_EVENTS_MAX,
  TEAM_EVENTS_PAGE,
  teamEventsQueryOptions,
} from '../../queries/teams'
import { formatDateTime } from '@/lib/formatDate'

export function TeamEventsCard({ teamId }: { teamId: string }) {
  const { t } = useTranslation('teams')
  const [limit, setLimit] = useState(TEAM_EVENTS_PAGE)
  const { data, error, isFetching, refetch } = useQuery(
    teamEventsQueryOptions(teamId, true, limit),
  )
  const events = data ?? []
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('events.title')}</CardTitle>
        {events.length > 0 ? (
          <ExportCsvButton
            filename="team-activity.csv"
            rows={() => [
              [
                t('events.csv.time'),
                t('events.csv.actor'),
                t('events.csv.action'),
                t('events.csv.subject'),
                t('events.csv.detail'),
              ],
              ...events.map((e) => [
                e.created_at,
                e.actor_name,
                e.action,
                e.subject,
                e.detail ?? '',
              ]),
            ]}
          />
        ) : null}
      </CardHeader>
      <CardContent>
        {data === undefined && error ? (
          <LoadError error={error} onRetry={() => void refetch()} />
        ) : events.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('events.empty')}</p>
        ) : (
          <ul className="space-y-1 text-sm">
            {events.map((e) => (
              <li key={e.id} className="flex flex-wrap gap-x-2">
                <time className="text-muted-foreground" dateTime={e.created_at}>
                  {formatDateTime(new Date(e.created_at))}
                </time>
                <span className="font-medium">{e.actor_name}</span>
                <code className="text-xs">{e.action}</code>
                <span>{e.subject}</span>
                <span className="text-muted-foreground">{e.detail}</span>
              </li>
            ))}
          </ul>
        )}
        {events.length >= limit && limit < TEAM_EVENTS_MAX ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="mt-3"
            disabled={isFetching}
            onClick={() =>
              setLimit((n) => Math.min(n + TEAM_EVENTS_PAGE, TEAM_EVENTS_MAX))
            }
          >
            {t('events.loadMore')}
          </Button>
        ) : null}
      </CardContent>
    </Card>
  )
}
