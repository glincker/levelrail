import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CheckCheckGlassIcon } from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { GlassTile } from '@/components/ui/glass-tile'
import { formatDuration } from '@/lib/goDuration'
import {
  platformReceiptQueryOptions,
  type ReceiptStatus,
} from '../../queries/platformReceipt'

/** PlatformReceiptCard shows what the platform did on its own in the last 7 days. */
export function PlatformReceiptCard() {
  const { t, i18n } = useTranslation('platformReceipt')
  const { data } = useQuery(platformReceiptQueryOptions())
  if (!data) return null

  const number = (n: number) =>
    new Intl.NumberFormat(i18n.language, { maximumFractionDigits: 1 }).format(n)
  const figure = (status: ReceiptStatus, value: string | null) => {
    if (status === 'not_measured' || value === null) return t('notMeasured')
    return status === 'at_least' ? t('atLeast', { value }) : value
  }
  const { idle_sleep: sleep, wakes } = data
  const rows: [string, string][] = [
    ['idleSleeps', figure(sleep.status, number(sleep.sleeps))],
    [
      'asleep',
      figure(
        sleep.status,
        // The formatter prints nothing for a zero duration.
        sleep.asleep_seconds
          ? formatDuration(sleep.asleep_seconds * 1000, i18n.language)
          : number(0),
      ),
    ],
    [
      'memory',
      figure(
        sleep.status,
        sleep.memory_gib_hours === null
          ? null
          : t('gibHours', { value: number(sleep.memory_gib_hours) }),
      ),
    ],
    ['wakes', figure(wakes.status, number(wakes.wakes))],
    [
      'wakeTime',
      figure(
        wakes.status,
        wakes.p95_ms === null ? null : `${number(wakes.p95_ms)} ms`,
      ),
    ],
    ...(
      [
        ['unhealthyRestarts', data.unhealthy_restarts],
        ['stoppedRestarts', data.stopped_restarts],
        ['rollbacks', data.auto_rollbacks],
        ['proven', data.restore_proven_backups],
        ['requests', data.requests_served_on_wake],
      ] as const
    ).map(([key, c]): [string, string] => [
      key,
      figure(c.status, number(c.count)),
    ]),
  ]

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <GlassTile size="sm" tone="muted">
            <CheckCheckGlassIcon />
          </GlassTile>
          {t('title')}
        </CardTitle>
      </CardHeader>
      <CardContent>
        <dl className="grid grid-cols-2 gap-2 lg:grid-cols-5">
          {rows.map(([key, value]) => (
            <div
              key={key}
              className="flex min-w-0 flex-col-reverse justify-end rounded-lg border border-border px-3 py-2"
            >
              <dt className="text-xs text-muted-foreground">{t(key)}</dt>
              <dd className="text-base font-semibold text-foreground tabular-nums">
                {value}
              </dd>
            </div>
          ))}
        </dl>
      </CardContent>
    </Card>
  )
}

// ref: 1aba5d5432b9
