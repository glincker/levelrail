import { lazy, Suspense, useState } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { BellRingGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { AlertDefaultsPanel } from '../components/AlertDefaultsPanel'
import { AlertInboxPanel } from '../components/AlertInboxPanel'
import { AlertHistoryTable } from '../components/AlertHistoryTable'
import { AlertSilencesPanel } from '../components/AlertSilencesPanel'
import { AlertRoutingPanel } from '../components/alert-routing/AlertRoutingPanel'
import { CoverageMatrix } from '../components/alerts/CoverageMatrix'
import { MaintenanceWindowsPanel } from '../components/MaintenanceWindowsPanel'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { AckAlertPrompt } from '../components/inbox/AckAlertPrompt'
import { PageHeader } from '@/components/shell/PageHeader'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { SkeletonTile } from '@/components/kit/Skeleton'
import { useAlertsPageState } from './alertsPageState'

const TuningPanel = lazy(() => import('../components/alert-tuning/TuningPanel'))

type SidePanel =
  'coverage' | 'defaults' | 'routing' | 'silences' | 'maintenance' | 'tuning'

// Platform-wide alert activity: what fired and what happened to each
// notification, plus the silences and maintenance windows that mute
// alerts. Per-app rules stay on /apps/$name/alerts.
export const Route = createFileRoute('/alerts')({
  component: AlertsPage,
})

function TuningTab() {
  return (
    <Suspense fallback={<SkeletonTile className="h-32" />}>
      <TuningPanel />
    </Suspense>
  )
}

function AlertsPage() {
  const { t } = useTranslation('inbox')
  const { t: tr } = useTranslation('alertRouting')
  const { t: tt } = useTranslation('alertTuning')
  const { t: tc } = useTranslation('alertCoverage')
  const { t: tOutage } = useTranslation('outageRecovery')
  const { state, unread, error, retry } = useAlertsPageState()
  const [panel, setPanel] = useState<SidePanel | null>(null)
  return (
    <div className="space-y-6">
      <div className="flex items-start gap-3">
        <div className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground">
          <BellRingGlassIcon className="size-5" aria-hidden="true" />
        </div>
        <PageHeader
          title={t('pageUi.title')}
          description={t('pageUi.description')}
          actions={
            <Link
              to="/recover"
              className="text-sm underline underline-offset-4"
            >
              {tOutage('page.link')}
            </Link>
          }
        />
      </div>
      <AckAlertPrompt />
      {state === 'loading' && (
        <div
          role="status"
          aria-busy="true"
          aria-label={t('alertsPage.loading')}
        >
          <SkeletonTile className="h-40" />
        </div>
      )}
      {state === 'error' && (
        <div className="space-y-2">
          <ApiErrorAlert error={error} />
          <Button type="button" size="sm" variant="outline" onClick={retry}>
            {t('alertsPage.retry')}
          </Button>
        </div>
      )}
      {state === 'empty' && (
        <div className="space-y-4">
          <EmptyState
            icon={<BellRingGlassIcon size="1.4em" />}
            title={t('alertsPage.emptyTitle')}
            description={t('alertsPage.emptyBody')}
            action={
              <Button
                size="sm"
                render={<Link to="/settings/notification-channels" />}
              >
                {t('alertsPage.setup')}
              </Button>
            }
          />
          <nav
            aria-label={t('alertsPage.more')}
            className="flex flex-wrap items-center gap-2"
          >
            {(
              [
                ['coverage', tc('tab')],
                ['defaults', t('defaults.tab')],
                ['routing', tr('tab')],
                ['silences', t('alertsPage.silences')],
                ['maintenance', t('alertsPage.maintenance')],
                ['tuning', tt('tab')],
              ] as const
            ).map(([id, label]) => (
              <Button
                key={id}
                type="button"
                size="sm"
                variant={panel === id ? 'secondary' : 'outline'}
                aria-pressed={panel === id}
                onClick={() => {
                  setPanel(panel === id ? null : id)
                }}
              >
                {label}
              </Button>
            ))}
          </nav>
          {panel === 'coverage' && <CoverageMatrix />}
          {panel === 'defaults' && <AlertDefaultsPanel />}
          {panel === 'routing' && <AlertRoutingPanel />}
          {panel === 'silences' && <AlertSilencesPanel />}
          {panel === 'maintenance' && <MaintenanceWindowsPanel />}
          {panel === 'tuning' && <TuningTab />}
        </div>
      )}
      {(state === 'idle' || state === 'active') && (
        <Tabs defaultValue="inbox">
          <TabsList>
            <TabsTrigger
              value="inbox"
              aria-label={
                state === 'active'
                  ? `${t('tab')} (${t('unreadCount', { count: unread })})`
                  : undefined
              }
            >
              {t('tab')}
              {state === 'active' ? (
                <Badge variant="muted">{unread}</Badge>
              ) : null}
            </TabsTrigger>
            <TabsTrigger value="coverage">{tc('tab')}</TabsTrigger>
            <TabsTrigger value="history">{t('pageUi.history')}</TabsTrigger>
            <TabsTrigger value="routing">{tr('tab')}</TabsTrigger>
            <TabsTrigger value="silences">{t('pageUi.silences')}</TabsTrigger>
            <TabsTrigger value="maintenance">
              {t('pageUi.maintenance')}
            </TabsTrigger>
            <TabsTrigger value="defaults">{t('defaults.tab')}</TabsTrigger>
            <TabsTrigger value="tuning">{tt('tab')}</TabsTrigger>
          </TabsList>
          <TabsContent value="coverage" className="pt-3">
            <CoverageMatrix />
          </TabsContent>
          <TabsContent value="defaults" className="pt-3">
            <AlertDefaultsPanel />
          </TabsContent>
          <TabsContent value="tuning" className="pt-3">
            <TuningTab />
          </TabsContent>
          <TabsContent value="routing" className="pt-3">
            <AlertRoutingPanel />
          </TabsContent>
          <TabsContent value="inbox" className="pt-3">
            <AlertInboxPanel />
          </TabsContent>
          <TabsContent value="history" className="pt-3">
            <AlertHistoryTable />
          </TabsContent>
          <TabsContent value="silences" className="pt-3">
            <AlertSilencesPanel />
          </TabsContent>
          <TabsContent value="maintenance" className="pt-3">
            <MaintenanceWindowsPanel />
          </TabsContent>
        </Tabs>
      )}
    </div>
  )
}
