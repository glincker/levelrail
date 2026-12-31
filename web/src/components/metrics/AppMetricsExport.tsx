import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  downloadText,
  toCsv,
  toJson,
} from '@/components/databases/monitoring/exportMetrics'
import { chartPointBudget } from '@/lib/chartSeries'
import {
  resolveMetricsRange,
  type MetricsSearch,
} from '@/lib/observabilitySearch'
import { metricSeriesQueryOptions } from '@/queries/metrics'
import { APP_EXPORT_METRICS, appMetricsTable } from './exportAppMetrics'

const FORMATS = {
  csv: { mime: 'text/csv', render: toCsv },
  json: { mime: 'application/json', render: toJson },
} as const

export function AppMetricsExport({
  appName,
  search,
}: {
  appName: string
  search: MetricsSearch
}) {
  const { t } = useTranslation('observability')
  const queryClient = useQueryClient()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const run = async (format: keyof typeof FORMATS) => {
    setBusy(true)
    setError(null)
    try {
      const range = resolveMetricsRange(search)
      const params = {
        from: range.from,
        to: range.to,
        maxPoints: chartPointBudget(window.innerWidth),
      }
      const series = await Promise.all(
        APP_EXPORT_METRICS.map(({ metric }) =>
          queryClient.fetchQuery(
            metricSeriesQueryOptions(appName, metric, params),
          ),
        ),
      )
      const table = appMetricsTable(series)
      if (table.rows.length === 0) {
        setError(t('export.empty'))
        return
      }
      const { mime, render } = FORMATS[format]
      downloadText(`${appName}-metrics.${format}`, mime, render(table))
    } catch (err) {
      setError(err instanceof Error ? err.message : t('export.failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex flex-wrap items-center justify-end gap-2">
      {error ? (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {error}
        </p>
      ) : null}
      {(['csv', 'json'] as const).map((format) => (
        <Button
          key={format}
          type="button"
          variant="outline"
          size="sm"
          disabled={busy}
          onClick={() => {
            void run(format)
          }}
        >
          {t(`export.${format}`)}
        </Button>
      ))}
    </div>
  )
}

// ref: 3d893fd4475e
