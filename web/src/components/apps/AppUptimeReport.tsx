import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { AppStatusPageCard } from './AppStatusPageCard'

interface UptimeRow {
  component: string
  target: string
  uptime_percent: number | null
  probes: number
  down_probes?: number
  days_with_data?: number
  summary: string
}

interface UptimeReport {
  month: string
  rows: UptimeRow[]
}

function currentMonth(): string {
  return new Date().toISOString().slice(0, 7)
}

/** The app's status page switch, then its monthly availability. */
export function AppUptimeReport({ app }: Readonly<{ app: string }>) {
  return (
    <>
      <AppStatusPageCard app={app} />
      <UptimeFigures app={app} />
    </>
  )
}

// Monthly availability from the status page probes.
function UptimeFigures({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('settingsKit')
  const [month, setMonth] = useState(currentMonth)
  const report = useQuery({
    queryKey: ['status-page', 'uptime-report', month],
    queryFn: async (): Promise<UptimeReport> => {
      const res = await fetch(
        `/api/v1/status-page/uptime-report?month=${encodeURIComponent(month)}`,
      )
      if (!res.ok) throw new Error(`uptime report: ${res.status}`)
      return (await res.json()) as UptimeReport
    },
    retry: false,
  })
  if (report.isPending) return null
  // A failed request says nothing about whether the app is listed.
  if (report.isError) {
    return (
      <section
        aria-label={t('healthPage.uptime.title')}
        className="flex flex-wrap items-center gap-3 rounded-lg border border-border bg-card p-3"
      >
        <p role="alert" className="min-w-0 flex-1 basis-52 text-sm">
          {t('healthPage.uptime.failed')}
        </p>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => void report.refetch()}
        >
          {t('healthPage.uptime.retry')}
        </Button>
      </section>
    )
  }
  const row = report.data.rows.find((r) => r.target === app)

  // Without a row this month and on the current month, the app is not listed.
  if (!row && month === currentMonth()) {
    return (
      <section className="flex flex-wrap items-center gap-3 rounded-lg border border-border bg-card p-3">
        <p className="min-w-0 flex-1 basis-52 text-sm">
          {t('healthPage.uptime.cta')}
        </p>
      </section>
    )
  }

  const percent = row?.uptime_percent ?? null
  return (
    <section
      aria-label={t('healthPage.uptime.title')}
      className="space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-center gap-3">
        <h2 className="text-sm font-semibold">
          {t('healthPage.uptime.title')}
        </h2>
        {percent !== null ? (
          <span className="text-xl font-semibold tabular-nums">
            {percent.toFixed(2)}%
          </span>
        ) : null}
        <input
          type="month"
          value={month}
          max={currentMonth()}
          aria-label={t('healthPage.uptime.month')}
          onChange={(e) => e.target.value && setMonth(e.target.value)}
          className="ml-auto rounded-md border border-input bg-background px-2 py-1 text-sm"
        />
      </div>
      {row && percent !== null ? (
        <>
          <svg
            role="img"
            aria-label={row.summary}
            viewBox="0 0 100 4"
            preserveAspectRatio="none"
            className="h-3 w-full overflow-hidden rounded-full"
          >
            <rect width="100" height="4" className="fill-tone-danger" />
            <rect width={percent} height="4" className="fill-tone-success" />
          </svg>
          <p className="text-xs text-muted-foreground">
            {t('healthPage.uptime.detail', {
              failed: row.down_probes ?? 0,
              probes: row.probes,
              days: row.days_with_data ?? 0,
            })}
          </p>
        </>
      ) : (
        <p className="text-sm text-muted-foreground">
          {t('healthPage.uptime.noData')}
        </p>
      )}
    </section>
  )
}
