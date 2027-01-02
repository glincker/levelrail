import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  Area,
  AreaChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import {
  chartMuted,
  chartTooltipStyle,
  seriesColor,
} from '../../lib/chartPalette'
import { formatSize } from '../../lib/format'
import { useNodeAppUsage } from '../../queries/serverUsage'
import { stackApps, type UsageMetric } from './stackApps'
import { SWATCH } from './swatch'

const MAX_SERIES = 5
const METRICS: readonly UsageMetric[] = ['memory', 'cpu']

export function AppUsageCard({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation('nodes')
  const { data, isPending, isError } = useNodeAppUsage(nodeId)
  const [metric, setMetric] = useState<UsageMetric>('memory')

  if (isError) return null
  const apps = data?.apps ?? []
  const biggest = apps[0]
  const { series, rows } = stackApps(
    apps,
    metric,
    MAX_SERIES,
    t('serverUsage.other'),
  )
  const format = (v: number) =>
    metric === 'memory' ? formatSize(v) : `${v.toFixed(1)}%`

  return (
    <Card className="rounded-xl">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
        <CardTitle>{t('serverUsage.title')}</CardTitle>
        <div className="flex gap-1">
          {METRICS.map((m) => (
            <Button
              key={m}
              size="sm"
              variant={metric === m ? 'secondary' : 'ghost'}
              aria-pressed={metric === m}
              onClick={() => setMetric(m)}
            >
              {t(`serverUsage.${m}`)}
            </Button>
          ))}
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        {isPending ? (
          <Skeleton className="h-56 w-full" />
        ) : !biggest ? (
          <p className="text-sm text-muted-foreground">
            {t('serverUsage.empty')}
          </p>
        ) : (
          <>
            <figure className="h-56 w-full" aria-label={t('serverUsage.title')}>
              <ResponsiveContainer width="100%" height="100%">
                <AreaChart data={rows}>
                  <XAxis
                    dataKey="time"
                    tick={{ fontSize: 10 }}
                    minTickGap={32}
                    stroke="currentColor"
                    className="text-muted-foreground"
                  />
                  <YAxis
                    tick={{ fontSize: 10 }}
                    width={64}
                    tickFormatter={format}
                    stroke="currentColor"
                    className="text-muted-foreground"
                  />
                  <Tooltip
                    contentStyle={chartTooltipStyle}
                    formatter={(v, name) => [format(Number(v)), String(name)]}
                  />
                  {series.map((s, i) => (
                    <Area
                      key={s.key}
                      dataKey={s.key}
                      name={s.label}
                      stackId="apps"
                      stroke={s.other ? chartMuted : seriesColor(i)}
                      fill={s.other ? chartMuted : seriesColor(i)}
                      fillOpacity={0.5}
                      isAnimationActive={false}
                    />
                  ))}
                </AreaChart>
              </ResponsiveContainer>
            </figure>
            <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
              {series.map((s, i) => (
                <li key={s.key} className="flex items-center gap-1.5">
                  <span
                    aria-hidden="true"
                    className={`size-2.5 rounded-sm ${s.other ? 'bg-[var(--chart-muted)]' : SWATCH[i % SWATCH.length]}`}
                  />
                  {s.label}
                </li>
              ))}
            </ul>
            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border pt-3">
              <p className="min-w-0 break-words text-sm">
                {t(
                  biggest.memory_limit_bytes > 0
                    ? 'serverUsage.biggestLimited'
                    : 'serverUsage.biggestUnlimited',
                  {
                    app: biggest.app,
                    used: formatSize(biggest.memory_bytes),
                    limit: formatSize(biggest.memory_limit_bytes),
                  },
                )}
              </p>
              <Button
                size="sm"
                render={
                  <Link
                    to="/apps/$name/resources"
                    params={{ name: biggest.app }}
                  />
                }
                nativeButton={false}
              >
                {t(
                  biggest.memory_limit_bytes > 0
                    ? 'serverUsage.changeLimit'
                    : 'serverUsage.setLimit',
                )}
              </Button>
            </div>
          </>
        )}
      </CardContent>
    </Card>
  )
}

// ref: a2ad46a0a573
