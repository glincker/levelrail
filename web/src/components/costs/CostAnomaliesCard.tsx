import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  Bar,
  BarChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { chartDanger, chartMuted } from '../../lib/chartPalette'
import { formatMoney } from '../../lib/usageFormat'
import { ApiError } from '../../lib/apiError'
import { LoadError } from '../LoadError'
import { useCostAnomalies } from '../../queries/costAnomalies'

// Window shown; the API accepts 1 to 30 days.
const WINDOW_DAYS = 7

export function CostAnomaliesCard() {
  const { t } = useTranslation('costAnomalies')
  const query = useCostAnomalies(WINDOW_DAYS)
  if (query.isError) {
    // 501 means cost tracking is off; nothing useful to show.
    if (query.error instanceof ApiError && query.error.status === 501)
      return null
    return (
      <LoadError error={query.error} onRetry={() => void query.refetch()} />
    )
  }
  const data = query.data
  if (!data || data.anomalies.length === 0) return null
  const rows = data.anomalies.map((a) => ({
    name: a.key === 'total' ? t('total') : a.key,
    baseline: a.baseline,
    today: a.today,
  }))
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <p className="text-sm text-muted-foreground">
          {t('rule', {
            multiplier: data.multiplier,
            amount: formatMoney(data.min_amount, data.currency),
            days: data.baseline_days,
          })}
        </p>
      </CardHeader>
      <CardContent className="space-y-3">
        <figure aria-label={t('chart')} className="h-40 w-full">
          <ResponsiveContainer width="100%" height="100%">
            <BarChart
              data={rows}
              margin={{ top: 4, right: 8, left: 0, bottom: 0 }}
            >
              <XAxis
                dataKey="name"
                tick={{ fontSize: 10 }}
                stroke="currentColor"
                className="text-muted-foreground"
              />
              <YAxis
                tick={{ fontSize: 10 }}
                width={56}
                tickFormatter={(v: number) => formatMoney(v, data.currency)}
                stroke="currentColor"
                className="text-muted-foreground"
              />
              <Tooltip
                formatter={(v, n) => [
                  formatMoney(Number(v), data.currency),
                  String(n),
                ]}
              />
              <Bar
                dataKey="baseline"
                name={t('baseline')}
                fill={chartMuted}
                isAnimationActive={false}
              />
              <Bar
                dataKey="today"
                name={t('amount')}
                fill={chartDanger}
                isAnimationActive={false}
              />
            </BarChart>
          </ResponsiveContainer>
        </figure>
        <div className="overflow-x-auto">
          <table className="w-full text-sm">
            <thead className="text-left text-xs text-muted-foreground">
              <tr>
                <th scope="col" className="py-1 font-normal">
                  {t('app')}
                </th>
                <th scope="col" className="py-1 font-normal">
                  {t('day')}
                </th>
                <th scope="col" className="py-1 text-right font-normal">
                  {t('amount')}
                </th>
                <th scope="col" className="py-1 text-right font-normal">
                  {t('baseline')}
                </th>
                <th scope="col" className="py-1 font-normal">
                  {t('driver')}
                </th>
              </tr>
            </thead>
            <tbody className="divide-y tabular-nums">
              {data.anomalies.map((a) => (
                <tr key={`${a.key}|${a.day}`}>
                  <td className="py-1.5 font-medium">
                    {a.key === 'total' ? (
                      t('total')
                    ) : (
                      <Link
                        to="/apps/$name"
                        params={{ name: a.key }}
                        className="hover:underline"
                      >
                        {a.key}
                      </Link>
                    )}
                  </td>
                  <td className="py-1.5">{a.day}</td>
                  <td className="py-1.5 text-right text-tone-danger">
                    {formatMoney(a.today, data.currency)}
                  </td>
                  <td className="py-1.5 text-right text-muted-foreground">
                    {formatMoney(a.baseline, data.currency)}
                  </td>
                  <td className="py-1.5">
                    {a.driver === '' || a.driver === a.key ? (
                      <span className="text-muted-foreground">{t('self')}</span>
                    ) : (
                      <Link
                        to="/apps/$name"
                        params={{ name: a.driver }}
                        className="hover:underline"
                      >
                        {a.driver}
                      </Link>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </CardContent>
    </Card>
  )
}

// ref: ab9f18041a61
