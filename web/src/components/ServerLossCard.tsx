import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { formatRelativeTime } from '../lib/relativeTime'
import {
  useServerLoss,
  type ServerLossItem,
  type ServerLossReport,
} from '../queries/serverLoss'

// An age as a relative time, without reading the clock during render.
function ago(seconds: number): string {
  return formatRelativeTime(new Date(0).toISOString(), seconds * 1000)
}

function DataRow({ item }: { item: ServerLossItem }) {
  const { t } = useTranslation('serverLoss')
  const owner =
    item.kind === 'database'
      ? t('database')
      : item.kind === 'host_path'
        ? t('hostPath', { app: item.app })
        : item.app
  return (
    <li className="space-y-1 py-3 first:pt-0 last:pb-0">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm font-medium break-all text-foreground">
          {item.name}{' '}
          <span className="text-xs font-normal text-muted-foreground">
            {owner}
          </span>
        </p>
        <Badge variant={item.status === 'proven' ? 'success' : 'destructive'}>
          {t(`status.${item.status}`)}
        </Badge>
      </div>
      <p className="text-xs text-muted-foreground">
        {item.backup_age_seconds
          ? t('newestBackup', { when: ago(item.backup_age_seconds) })
          : null}
        {item.last_proven_at ? (
          <span className="block">
            {t('provenAt', {
              when: formatRelativeTime(item.last_proven_at),
            })}
          </span>
        ) : null}
      </p>
    </li>
  )
}

function Report({ report }: { report: ServerLossReport }) {
  const { t } = useTranslation('serverLoss')
  const { data, placed } = report
  const oldest = data.oldest_proven_backup_age_seconds
  return (
    <>
      {report.control_plane_lost ? (
        <Alert>
          <AlertDescription>{t('controlPlane')}</AlertDescription>
        </Alert>
      ) : null}
      <section className="space-y-2">
        <h3 className="text-sm font-medium">{t('fitTitle')}</h3>
        {placed.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('noWorkloads')}</p>
        ) : (
          <ul className="space-y-1">
            {placed.map((p) => (
              <li key={p.name} className="text-sm">
                <span className="font-medium">{p.name}</span>{' '}
                <span
                  className={
                    p.unplaced ? 'text-destructive' : 'text-muted-foreground'
                  }
                >
                  {p.unplaced
                    ? t('noRoom', { reason: p.unplaced })
                    : t('fits', { node: p.node_name || p.node_id })}
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>
      <section className="space-y-2">
        <h3 className="text-sm font-medium">{t('dataTitle')}</h3>
        {data.items.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('noData')}</p>
        ) : (
          <>
            <div className="flex flex-wrap gap-2">
              <Badge variant="muted">
                {t('summary.proven', { n: data.proven })}
              </Badge>
              <Badge variant="muted">
                {t('summary.unproven', { n: data.unproven })}
              </Badge>
              <Badge variant="muted">
                {t('summary.noBackup', { n: data.no_backup })}
              </Badge>
              <Badge variant="muted">
                {t('summary.unknown', { n: data.unknown })}
              </Badge>
            </div>
            {oldest ? (
              <p className="text-sm text-muted-foreground">
                {t('oldestProven', { when: ago(oldest) })}
              </p>
            ) : null}
            <ul className="divide-y divide-border">
              {data.items.map((item) => (
                <DataRow
                  key={`${item.kind}/${item.app ?? ''}/${item.name}`}
                  item={item}
                />
              ))}
            </ul>
          </>
        )}
      </section>
    </>
  )
}

// What losing this server costs: what fits elsewhere and how old the data would be.
export function ServerLossCard({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation('serverLoss')
  const loss = useServerLoss(nodeId)
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {loss.isPending ? (
          <Skeleton className="h-16 w-full" />
        ) : loss.isError ? (
          <div className="space-y-2 text-sm">
            <p>
              {t('loadFailed')} {loss.error.message}
            </p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void loss.refetch()}
            >
              {t('retry')}
            </Button>
          </div>
        ) : loss.data?.data ? (
          <Report report={loss.data} />
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: dfa6377b1b3c
