import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { currentMonth, useUptimeReport } from '../../queries/statusUptime'

export function UptimeMonth() {
  const { t } = useTranslation('statusPage')
  const [month, setMonth] = useState(currentMonth)
  const report = useUptimeReport(month)
  return (
    <div className="space-y-3 pt-3">
      <Input
        type="month"
        value={month}
        max={currentMonth()}
        aria-label={t('uptime.month')}
        className="max-w-44"
        onChange={(e) => {
          if (e.target.value) setMonth(e.target.value)
        }}
      />
      {report.isLoading ? <ListSkeleton rows={3} /> : null}
      {report.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {report.error.message}
        </p>
      ) : null}
      {report.data && report.data.rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('uptime.empty')}</p>
      ) : null}
      <ul className="divide-y divide-border">
        {report.data?.rows.map((r) => (
          <li key={r.component} className="flex flex-wrap gap-2 py-2 text-sm">
            <span className="min-w-0 flex-1 break-words">{r.component}</span>
            <span className="font-semibold tabular-nums">
              {r.uptime_percent === null
                ? t('settings.noData')
                : `${r.uptime_percent.toFixed(2)}%`}
            </span>
            <span className="w-full text-xs text-muted-foreground">
              {r.summary}
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}

// ref: ba90ae024d08
