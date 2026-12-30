import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  RefreshCwGlassIcon,
} from '@thesvg/ui-react'
import { InfoTip, StatusHero } from '@/components/kit'
import { PageHeader } from '@/components/shell/PageHeader'
import { HealthFindings } from '@/components/settings/health/HealthFindings'
import { HealthRuntime } from '@/components/settings/health/HealthRuntime'
import { HealthVitals } from '@/components/settings/health/HealthVitals'
import { TopProcessesCard } from '@/components/settings/health/TopProcessesCard'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { toast } from '@/components/ui/toast'
import { IntegrityCard } from '@/components/settings/IntegrityCard'
import { ReconcileGuardCard } from '@/components/settings/ReconcileGuardCard'
import { ServerFactsSection } from '@/components/settings/ServerFactsSection'
import { StoragePartsCard } from '@/components/settings/StoragePartsCard'
import { TelemetryStorageCard } from '@/components/settings/TelemetryStorageCard'
import { HotSpotsCard } from '@/components/settings/HotSpotsCard'
import { SlowRequestsCard } from '@/components/settings/SlowRequestsCard'
import {
  useApplyControlPlaneFix,
  useControlPlaneHealth,
  type CPHealthFix,
} from '../../queries/controlPlaneHealth'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import { StepUpDialog } from '../env/StepUpDialog'

const FootprintCard = lazy(() =>
  import('@/components/settings/FootprintCard').then((m) => ({
    default: m.FootprintCard,
  })),
)

const StatementTimingCard = lazy(() =>
  import('@/components/system/StatementTimingCard').then((m) => ({
    default: m.StatementTimingCard,
  })),
)

export function ControlPlaneHealthPage() {
  const { t } = useTranslation(['settings', 'images'])
  const { data, isPending, error, refetch, isFetching } =
    useControlPlaneHealth()
  const fix = useApplyControlPlaneFix()

  const gate = useStepUpGate((e) =>
    toast.add({
      title: t('controlPlaneHealth.fixFailed'),
      description: e instanceof Error ? e.message : String(e),
      type: 'error',
    }),
  )

  // A restore fix needs a fresh step-up, so every fix retries once after the dialog.
  const apply = (id: CPHealthFix) => {
    void gate.guard(
      { action: 'manage', app: 'integrity-restore' },
      async () => {
        await fix.mutateAsync({ fix: id })
        toast.add({
          title: t('controlPlaneHealth.fixApplied'),
          type: 'success',
        })
      },
    )
  }

  const findings = data?.findings ?? []
  const healthy = data?.status === 'ok' && findings.length === 0
  const fixable = findings.some((f) => f.fix)
  const dockerDown = findings.some((f) => f.id === 'docker_unreachable')

  return (
    <div className="mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
      <PageHeader
        title={t('controlPlaneHealth.title')}
        status={
          <InfoTip compact>{t('controlPlaneHealth.description')}</InfoTip>
        }
      />
      {isPending ? <Skeleton className="h-48 w-full" /> : null}
      {error ? (
        <Banner
          variant="critical"
          title={t('controlPlaneHealth.errorTitle')}
          action={
            <Button
              type="button"
              size="sm"
              onClick={() => {
                void refetch()
              }}
            >
              {t('controlPlaneHealth.retry')}
            </Button>
          }
        >
          {error.message}
        </Banner>
      ) : null}
      {data ? (
        <div className="space-y-(--glinr-page-gap)">
          <StatusHero
            tone={
              data.status === 'ok'
                ? 'success'
                : data.status === 'warn'
                  ? 'warning'
                  : 'danger'
            }
            icon={healthy ? <CircleCheckGlassIcon /> : <CircleAlertGlassIcon />}
            headline={
              dockerDown
                ? t('images:dockerProblem.title')
                : t(`controlPlaneHealth.status.${data.status}`)
            }
            detail={
              findings.length === 0 ? t('controlPlaneHealth.allClear') : null
            }
            actions={
              <Button
                type="button"
                variant={fixable ? 'outline' : 'default'}
                disabled={isFetching}
                onClick={() => {
                  void refetch()
                }}
              >
                <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
                {isFetching
                  ? t('controlPlaneHealth.rechecking')
                  : t('controlPlaneHealth.recheck')}
              </Button>
            }
          >
            <HealthVitals h={data} />
          </StatusHero>
          {findings.length > 0 ? (
            <HealthFindings
              findings={findings}
              pending={fix.isPending}
              onFix={apply}
              checking={isFetching}
              onRecheck={() => void refetch()}
            />
          ) : null}
          <Tabs defaultValue="runtime">
            <TabsList>
              {(['runtime', 'database', 'storage'] as const).map((id) => (
                <TabsTrigger key={id} value={id}>
                  {t(`controlPlaneHealth.tabs.${id}`)}
                </TabsTrigger>
              ))}
            </TabsList>
            <TabsContent value="runtime" className="space-y-(--glinr-page-gap)">
              <ReconcileGuardCard guard={data.reconcile.guard} />
              {data.idle_footprint ? (
                <Suspense fallback={<Skeleton className="h-40 w-full" />}>
                  <FootprintCard idle={data.idle_footprint} />
                </Suspense>
              ) : null}
              <HealthRuntime h={data} />
              <TopProcessesCard />
              <ServerFactsSection />
            </TabsContent>
            <TabsContent
              value="database"
              className="space-y-(--glinr-page-gap)"
            >
              <IntegrityCard />
              <Suspense fallback={<Skeleton className="h-24 w-full" />}>
                <StatementTimingCard />
              </Suspense>
              <SlowRequestsCard
                thresholdMs={data.slow_request_threshold_ms ?? 0}
                requests={data.slow_requests ?? []}
              />
              <HotSpotsCard
                routes={data.hot_routes ?? []}
                statements={data.db.hot_statements ?? []}
              />
              <Card>
                <CardHeader>
                  <CardTitle>
                    {t('controlPlaneHealth.slowQueries', {
                      count: data.db.slow_queries,
                      ms: data.db.slow_threshold_ms,
                    })}
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-2">
                  {(data.db.recent_slow ?? []).length === 0 ? (
                    <p className="text-sm text-muted-foreground">
                      {t('controlPlaneHealth.noSlowQueries')}
                    </p>
                  ) : (
                    (data.db.recent_slow ?? [])
                      .slice(-10)
                      .reverse()
                      .map((q) => (
                        <div
                          key={`${q.at}-${q.sql}`}
                          className="flex items-start justify-between gap-3 text-sm"
                        >
                          <code className="min-w-0 break-all">{q.sql}</code>
                          <span className="shrink-0 tabular-nums">
                            {q.duration_ms.toFixed(0)} ms
                          </span>
                        </div>
                      ))
                  )}
                </CardContent>
              </Card>
            </TabsContent>
            <TabsContent value="storage" className="space-y-(--glinr-page-gap)">
              <StoragePartsCard />
              <TelemetryStorageCard />
            </TabsContent>
          </Tabs>
        </div>
      ) : null}
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </div>
  )
}
