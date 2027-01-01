import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Card, CardContent } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { LoadError } from '@/components/LoadError'
import { costMonthlyUrl, useCostMonthly } from '../../queries/costMonthly'
import { formatMoney } from '../../lib/usageFormat'

function lastFullMonth(): string {
  const d = new Date()
  d.setUTCDate(1)
  d.setUTCMonth(d.getUTCMonth() - 1)
  return d.toISOString().slice(0, 7)
}

export function CostMonthlyTable() {
  const { t } = useTranslation('costs')
  const [month, setMonth] = useState(lastFullMonth)
  const { data, isPending, isError, error, refetch } = useCostMonthly(month)

  return (
    <Card>
      <CardContent className="space-y-3 pt-4">
        <div className="flex flex-wrap items-center gap-3">
          <h2 className="text-sm font-medium">{t('monthly.title')}</h2>
          <input
            type="month"
            value={month}
            max={new Date().toISOString().slice(0, 7)}
            onChange={(e) => e.target.value && setMonth(e.target.value)}
            aria-label={t('monthly.month')}
            className="rounded-md border border-input bg-background px-2 py-1 text-sm"
          />
          <Button
            size="sm"
            variant="outline"
            render={<a href={costMonthlyUrl(month, true)} download />}
          >
            {t('monthly.csv')}
          </Button>
        </div>
        {isPending ? (
          <Skeleton className="h-24 w-full" />
        ) : isError || !data ? (
          <LoadError
            title={t('monthly.error')}
            error={error}
            onRetry={() => void refetch()}
          />
        ) : data.projects.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('monthly.empty')}</p>
        ) : (
          <div className="overflow-x-auto">
            <table aria-label={t('monthly.title')} className="w-full text-sm">
              <thead>
                <tr className="text-left text-muted-foreground">
                  <th scope="col" className="py-2 font-medium">
                    {t('monthly.project')}
                  </th>
                  <th scope="col" className="py-2 font-medium">
                    {t('monthly.resource')}
                  </th>
                  <th scope="col" className="py-2 text-right font-medium">
                    {t('monthly.cost')}
                  </th>
                </tr>
              </thead>
              <tbody>
                {data.projects.map((p) => (
                  <ProjectRows
                    key={p.project_id}
                    p={p}
                    currency={data.currency}
                  />
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CardContent>
    </Card>
  )
}

function ProjectRows({
  p,
  currency,
}: {
  p: import('../../queries/costMonthly').CostMonthlyProject
  currency: string
}) {
  return (
    <>
      <tr className="border-t border-border bg-muted/40 font-medium">
        <th
          scope="row"
          colSpan={2}
          className="py-2 pr-3 text-left font-medium wrap-anywhere"
        >
          {p.project}
        </th>
        <td className="py-2 text-right whitespace-nowrap tabular-nums">
          {formatMoney(p.total, currency)}
        </td>
      </tr>
      {p.apps.map((a) => (
        <tr key={`${a.kind}:${a.name}`} className="text-muted-foreground">
          <td />
          <td className="py-1.5 pr-3 wrap-anywhere">{a.name}</td>
          <td className="py-1.5 text-right whitespace-nowrap tabular-nums">
            {formatMoney(a.total, currency)}
          </td>
        </tr>
      ))}
    </>
  )
}

// ref: c53e906f512f
