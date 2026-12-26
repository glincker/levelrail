import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { useRootAnswer } from '../../../hooks/useIsRoot'
import { formatBytes } from '../../../lib/modelPreflight'
import { scrollIfHashed } from '../../../lib/paletteFields'
import { useSystemProcesses } from '../../../queries/systemProcesses'

const DISK_PARTS = [
  'images',
  'containers',
  'volumes',
  'build_cache',
  'reclaimable',
] as const

export function TopProcessesCard() {
  const { t } = useTranslation('nodePressure')
  const { root } = useRootAnswer()
  const query = useSystemProcesses(root === true)
  if (root !== true) return null
  const data = query.data
  const processes = data?.processes ?? []
  const disk = data?.docker_disk

  return (
    <Card id="top-processes" ref={scrollIfHashed}>
      <CardHeader>
        <CardTitle>{t('processes.title')}</CardTitle>
        <CardDescription>{t('processes.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {query.isPending ? <Skeleton className="h-24 w-full" /> : null}
        {query.isError ? (
          <div className="flex flex-wrap items-center gap-2">
            <p role="alert" className="text-sm text-destructive">
              {query.error.message}
            </p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void query.refetch()}
            >
              {t('processes.retry')}
            </Button>
          </div>
        ) : null}
        {data && !data.supported ? (
          <p className="text-sm text-muted-foreground">
            {t('processes.unsupported')}
          </p>
        ) : null}
        {data?.supported ? (
          <>
            <ul className="divide-y divide-border rounded-lg border border-border">
              {processes.map((p) => (
                <li
                  key={p.pid}
                  className="flex items-center justify-between gap-3 px-3 py-1.5 text-sm"
                >
                  <span className="min-w-0 break-all font-mono">{p.name}</span>
                  <span className="shrink-0 tabular-nums">
                    {formatBytes(p.rss_bytes)}
                  </span>
                </li>
              ))}
            </ul>
            <p className="text-xs text-muted-foreground">
              {t('processes.shown', {
                shown: processes.length,
                total: data.total,
              })}
            </p>
          </>
        ) : null}
        {disk ? (
          <div className="space-y-1">
            <h3 className="text-sm font-medium">{t('processes.disk')}</h3>
            <dl className="flex flex-wrap gap-x-6 gap-y-1 text-sm">
              {DISK_PARTS.map((part) => (
                <div key={part} className="flex gap-2">
                  <dt className="text-muted-foreground">
                    {t(`processes.parts.${part}`)}
                  </dt>
                  <dd className="tabular-nums">
                    {formatBytes(disk[`${part}_bytes`])}
                  </dd>
                </div>
              ))}
            </dl>
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: f6d6382f6ca0
