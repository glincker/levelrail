import { lazy, Suspense } from 'react'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Button } from '@/components/ui/button'
import { PageHeader } from '@/components/shell/PageHeader'
import { SettingsCardSkeleton } from '@/components/settings/SettingsSkeletons'
import { postureQueryOptions } from '../../queries/securityCenter'
import {
  PostureChecklist,
  PostureScoreCard,
} from '../../components/security/PostureOverview'
import { SessionsPanel } from '../../components/security/SessionsPanel'
import { PolicyPanel } from '../../components/security/PolicyPanel'
import { RotationsPanel } from '../../components/security/RotationsPanel'
import { CompliancePanel } from '../../components/security/CompliancePanel'
import { AdvisoriesPanel } from '../../components/security/AdvisoriesPanel'
import { AdvisoriesCard } from '../../components/security/AdvisoriesCard'
import { ReachabilityPanel } from '../../components/security/ReachabilityPanel'
import { useIsRoot } from '../../hooks/useIsRoot'

const ExpiringSecretsCard = lazy(() =>
  import('../../components/security/ExpiringSecretsCard').then((m) => ({
    default: m.ExpiringSecretsCard,
  })),
)

// Lazy: an admin-only tab must not grow the route chunk.
const HostActionsCard = lazy(() =>
  import('../../components/security/HostActionsCard').then((m) => ({
    default: m.HostActionsCard,
  })),
)
const HostHardeningPanel = lazy(() =>
  import('../../components/security/HostHardeningPanel').then((m) => ({
    default: m.HostHardeningPanel,
  })),
)

const BrowserReportsPanel = lazy(() =>
  import('../../components/security/BrowserReportsPanel').then((m) => ({
    default: m.BrowserReportsPanel,
  })),
)

const EncryptionPanel = lazy(() =>
  import('../../components/security/EncryptionPanel').then((m) => ({
    default: m.EncryptionPanel,
  })),
)

const TABS = [
  'checklist',
  'sessions',
  'policy',
  'rotations',
  'compliance',
  'advisories',
  'exposure',
  'server',
  'encryption',
  'reports',
] as const
type SecurityTab = (typeof TABS)[number]

interface SecuritySearch {
  tab?: SecurityTab
}

// Plain function, not zod, so validateSearch stays out of the eager bundle.
function validateSecuritySearch(
  search: Record<string, unknown>,
): SecuritySearch {
  const tab = TABS.find((x) => x === search.tab)
  return tab && tab !== 'checklist' ? { tab } : {}
}

export const Route = createFileRoute('/security/')({
  validateSearch: validateSecuritySearch,
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(postureQueryOptions()),
  component: SecurityCenterPage,
  pendingComponent: () => <SettingsCardSkeleton rows={4} rowVariant="line" />,
})

function SecurityCenterPage() {
  const { t } = useTranslation('security')
  const { tab = 'checklist' } = Route.useSearch()
  const navigate = useNavigate({ from: Route.fullPath })
  const posture = useQuery(postureQueryOptions())
  const isRoot = useIsRoot()
  const setTab = (next: SecurityTab) => {
    void navigate({ search: next === 'checklist' ? {} : { tab: next } })
  }
  const toSessions = () => setTab('sessions')
  return (
    <div className="space-y-6">
      <PageHeader
        title={t('page.title')}
        description={t('page.description')}
        helpPath="/security-center"
      />
      <Tabs
        value={tab}
        onValueChange={(v) => setTab(TABS.find((x) => x === v) ?? 'checklist')}
      >
        <TabsList>
          <TabsTrigger value="checklist">
            {t('page.tabs.checklist')}
          </TabsTrigger>
          <TabsTrigger value="sessions">{t('page.tabs.sessions')}</TabsTrigger>
          <TabsTrigger value="policy">{t('page.tabs.policy')}</TabsTrigger>
          <TabsTrigger value="rotations">
            {t('page.tabs.rotations')}
          </TabsTrigger>
          <TabsTrigger value="compliance">
            {t('page.tabs.compliance')}
          </TabsTrigger>
          <TabsTrigger value="advisories">
            {t('page.tabs.advisories')}
          </TabsTrigger>
          {isRoot ? (
            <TabsTrigger value="exposure">
              {t('page.tabs.exposure')}
            </TabsTrigger>
          ) : null}
          {isRoot ? (
            <TabsTrigger value="server">{t('page.tabs.server')}</TabsTrigger>
          ) : null}
          {isRoot ? (
            <TabsTrigger value="encryption">
              {t('page.tabs.encryption')}
            </TabsTrigger>
          ) : null}
          {isRoot ? (
            <TabsTrigger value="reports">{t('page.tabs.reports')}</TabsTrigger>
          ) : null}
        </TabsList>
        <TabsContent value="checklist" className="space-y-6 pt-4">
          {posture.error ? (
            <div className="space-y-2 text-sm">
              <p className="text-destructive">{t('page.loadError')}</p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => void posture.refetch()}
              >
                {t('page.retry')}
              </Button>
            </div>
          ) : null}
          {posture.data ? (
            <>
              <PostureScoreCard posture={posture.data} />
              <AdvisoriesCard />
              {posture.data.account.length > 0 ? (
                <PostureChecklist
                  title={t('checklist.account')}
                  items={posture.data.account}
                  onReviewSessions={toSessions}
                />
              ) : null}
              {posture.data.full ? (
                <PostureChecklist
                  title={t('checklist.platform')}
                  items={posture.data.items}
                  onReviewSessions={toSessions}
                />
              ) : null}
            </>
          ) : null}
        </TabsContent>
        <TabsContent value="sessions" className="pt-4">
          <SessionsPanel />
        </TabsContent>
        <TabsContent value="policy" className="pt-4">
          <PolicyPanel />
        </TabsContent>
        <TabsContent value="rotations" className="pt-4">
          <div className="space-y-4">
            <Suspense fallback={null}>
              <ExpiringSecretsCard isRoot={isRoot} />
            </Suspense>
            <RotationsPanel />
          </div>
        </TabsContent>
        <TabsContent value="compliance" className="pt-4">
          <CompliancePanel />
        </TabsContent>
        <TabsContent value="advisories" className="pt-4">
          <AdvisoriesPanel />
        </TabsContent>
        {isRoot ? (
          <TabsContent value="exposure" className="pt-4">
            <ReachabilityPanel />
          </TabsContent>
        ) : null}
        {isRoot ? (
          <TabsContent value="server" className="pt-4">
            <Suspense fallback={<SettingsCardSkeleton rows={3} />}>
              <div className="space-y-4">
                <HostHardeningPanel />
                <HostActionsCard />
              </div>
            </Suspense>
          </TabsContent>
        ) : null}
        {isRoot ? (
          <TabsContent value="encryption" className="pt-4">
            <Suspense fallback={<SettingsCardSkeleton rows={4} />}>
              <EncryptionPanel />
            </Suspense>
          </TabsContent>
        ) : null}
        {isRoot ? (
          <TabsContent value="reports" className="pt-4">
            <Suspense fallback={<SettingsCardSkeleton rows={3} />}>
              <BrowserReportsPanel />
            </Suspense>
          </TabsContent>
        ) : null}
      </Tabs>
    </div>
  )
}
