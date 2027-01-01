import { lazy, Suspense, useState } from 'react'
import { Link, createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CoinsGlassIcon, DownloadGlassIcon } from '@thesvg/ui-react'
import { LoadError } from '@/components/LoadError'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { CostSectionTabs } from '@/components/shell/SectionTabGroups'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { BudgetsPanel } from '../components/usage/BudgetsPanel'
import { UsageSettingsDialog } from '../components/usage/UsageSettingsDialog'
import { UsageMovers, UsageSummary } from '../components/usage/UsageSummary'
import { UsageTable } from '../components/usage/UsageTable'
import { ApiError } from '../lib/apiError'
import { parseUsageSearch, USAGE_PERIODS } from '../lib/usagePeriod'
import { useUsageReport, useUsageSettings } from '../queries/usage'
import type { UsagePeriod } from '../types/usage'

const UsageChart = lazy(() =>
  import('../components/usage/UsageChart').then((m) => ({
    default: m.UsageChart,
  })),
)

export const Route = createFileRoute('/usage')({
  validateSearch: parseUsageSearch,
  component: UsagePage,
  pendingComponent: UsageSkeleton,
})

function UsageSkeleton() {
  return (
    <div className="space-y-4" aria-hidden="true">
      <Skeleton className="h-6 w-48" />
      <Skeleton className="h-24 w-full rounded-lg" />
      <Skeleton className="h-56 w-full rounded-lg" />
    </div>
  )
}

function UsagePage() {
  const { t } = useTranslation('usage')
  const { t: tCloud } = useTranslation('cloudAccounts')
  const { period = 'mtd' } = Route.useSearch()
  const navigate = Route.useNavigate()
  const setPeriod = (p: UsagePeriod) => {
    void navigate({ search: parseUsageSearch({ period: p }), replace: true })
  }
  const [pricesOpen, setPricesOpen] = useState(false)
  const report = useUsageReport(period)
  const settings = useUsageSettings()
  const canPrice = settings.isSuccess
  const settingsForbidden =
    settings.error instanceof ApiError && settings.error.status === 403
  const data = report.data

  return (
    <PageTemplate
      title={t('title')}
      description={t('description')}
      helpPath="/usage-and-cost"
      helpLabel={t('title')}
      tabs={<CostSectionTabs />}
      actions={
        <>
          {canPrice ? (
            <Button variant="outline" onClick={() => setPricesOpen(true)}>
              {t('settings.open')}
            </Button>
          ) : null}
          <Button variant="outline" render={<Link to="/integrations" />}>
            {tCloud('spend.usageLink')}
          </Button>
          <Button
            variant="outline"
            render={
              <a
                href={`/api/v1/usage/report?period=${period}&format=csv`}
                download
              />
            }
          >
            <DownloadGlassIcon size="1.4em" />
            {t('export.csv')}
          </Button>
          <Button
            variant="outline"
            render={
              <a
                href={`/api/v1/usage/report?period=${period}&format=csv&group=team`}
                download
              />
            }
          >
            <DownloadGlassIcon size="1.4em" />
            {t('export.teamCsv')}
          </Button>
        </>
      }
    >
      <div
        className="flex flex-wrap gap-1"
        role="group"
        aria-label={t('period.label')}
      >
        {USAGE_PERIODS.map((p) => (
          <Button
            key={p}
            size="sm"
            variant={period === p ? 'secondary' : 'ghost'}
            aria-pressed={period === p}
            onClick={() => setPeriod(p)}
          >
            {t(`period.${p}`)}
          </Button>
        ))}
      </div>
      {report.isPending ? (
        <UsageSkeleton />
      ) : report.isError ? (
        <LoadError error={report.error} onRetry={() => void report.refetch()} />
      ) : data ? (
        <>
          {!data.telemetry_available ? (
            <EmptyState
              icon={<CoinsGlassIcon size="1.4em" />}
              title={t('empty.noTelemetryTitle')}
              description={t('empty.noTelemetryDescription')}
            />
          ) : !data.configured ? (
            <EmptyState
              icon={<CoinsGlassIcon size="1.4em" />}
              title={t('empty.notConfiguredTitle')}
              description={
                settingsForbidden || !canPrice
                  ? t('empty.notConfiguredAskAdmin')
                  : t('empty.notConfiguredDescription')
              }
              action={
                canPrice ? (
                  <Button onClick={() => setPricesOpen(true)}>
                    {t('empty.configure')}
                  </Button>
                ) : undefined
              }
            />
          ) : null}
          {data.unpriced_nodes.length > 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('unpriced', { nodes: data.unpriced_nodes.join(', ') })}
              {canPrice ? (
                <Button
                  variant="link"
                  size="sm"
                  onClick={() => setPricesOpen(true)}
                >
                  {t('settings.open')}
                </Button>
              ) : null}
            </p>
          ) : null}
          <UsageSummary report={data} />
          <Suspense fallback={<Skeleton className="h-56 w-full rounded-lg" />}>
            <UsageChart report={data} />
          </Suspense>
          <UsageTable report={data} />
          <UsageMovers report={data} />
        </>
      ) : null}
      <BudgetsPanel />
      {pricesOpen && settings.data ? (
        <UsageSettingsDialog
          open
          onOpenChange={setPricesOpen}
          data={settings.data}
        />
      ) : null}
    </PageTemplate>
  )
}
