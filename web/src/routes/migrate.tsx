import { lazy, Suspense } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowLeftRightGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { LoadError } from '@/components/LoadError'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { MigrateChecklistCard } from '../components/migrate/MigrateChecklistCard'
import { MigrateStart } from '../components/migrate/MigrateStart'
import { MigratePlan } from '../components/migrate/MigratePlan'
import { ProcessImport } from '../components/migrate/ProcessImport'
import { MigrateVerifyCard } from '../components/migrate/MigrateVerifyCard'
import { PortTakeoverPanel } from '../components/PortTakeoverPanel'
import { useMigrateChecklists } from '../queries/migrateWizard'
import { isMigrateSource, type MigrateSource } from '../lib/migrateSources'

const TABS = ['start', 'plan', 'cutover', 'agent', 'takeover', 'adopt'] as const
type MigrateTab = (typeof TABS)[number]

interface MigrateSearch {
  from?: MigrateSource
  tab?: MigrateTab
}

const MigrateAgentPanel = lazy(() =>
  import('../components/migrate/MigrateAgentPanel').then((m) => ({
    default: m.MigrateAgentPanel,
  })),
)

const AdoptPanel = lazy(() =>
  import('../components/migrate/AdoptPanel').then((m) => ({
    default: m.AdoptPanel,
  })),
)

export const Route = createFileRoute('/migrate')({
  validateSearch: (s: Record<string, unknown>): MigrateSearch => ({
    from: isMigrateSource(s.from) ? s.from : undefined,
    tab: TABS.find((v) => v === s.tab),
  }),
  component: MigratePage,
})

function CutoverTab() {
  const { t } = useTranslation('migrate')
  const q = useMigrateChecklists()
  if (q.isPending) return <Skeleton className="h-40 w-full rounded-lg" />
  if (q.isError) {
    return (
      <LoadError
        title={t('cutover.loadError')}
        error={q.error}
        onRetry={() => void q.refetch()}
      />
    )
  }
  if (q.data.length === 0) {
    return (
      <EmptyState
        icon={<ArrowLeftRightGlassIcon className="size-6" />}
        title={t('cutover.empty')}
        description={t('cutover.emptyHint')}
      />
    )
  }
  return (
    <div className="space-y-4">
      {q.data.map((c) => (
        <MigrateChecklistCard key={c.app} checklist={c} />
      ))}
    </div>
  )
}

function MigratePage() {
  const { t } = useTranslation('migrate')
  const { from, tab = 'start' } = Route.useSearch()
  const navigate = Route.useNavigate()
  const setTab = (v: string) => {
    void navigate({ search: { from, tab: TABS.find((x) => x === v) } })
  }
  return (
    <PageTemplate
      icon={<ArrowLeftRightGlassIcon size="1.4em" />}
      title={t('title')}
      description={t('description')}
    >
      <Tabs value={tab} onValueChange={(v) => setTab(String(v))}>
        <TabsList>
          <TabsTrigger value="start">{t('tabs.start')}</TabsTrigger>
          <TabsTrigger value="plan">{t('tabs.plan')}</TabsTrigger>
          <TabsTrigger value="cutover">{t('tabs.cutover')}</TabsTrigger>
          <TabsTrigger value="agent">{t('tabs.agent')}</TabsTrigger>
          <TabsTrigger value="takeover">{t('tabs.takeover')}</TabsTrigger>
          <TabsTrigger value="adopt">{t('tabs.adopt')}</TabsTrigger>
        </TabsList>
        <TabsContent value="start">
          <MigrateStart
            source={from}
            onPick={(s) => void navigate({ search: { from: s } })}
          />
        </TabsContent>
        <TabsContent value="plan">
          <MigratePlan onOpenCutover={() => setTab('cutover')} />
          <ProcessImport />
        </TabsContent>
        <TabsContent value="cutover">
          <div className="space-y-4">
            <MigrateVerifyCard />
            <CutoverTab />
          </div>
        </TabsContent>
        <TabsContent value="agent">
          <Suspense fallback={<Skeleton className="h-40 w-full rounded-lg" />}>
            <MigrateAgentPanel />
          </Suspense>
        </TabsContent>
        <TabsContent value="takeover">
          <PortTakeoverPanel />
        </TabsContent>
        <TabsContent value="adopt">
          <Suspense fallback={<Skeleton className="h-40 w-full rounded-lg" />}>
            <AdoptPanel />
          </Suspense>
        </TabsContent>
      </Tabs>
    </PageTemplate>
  )
}
