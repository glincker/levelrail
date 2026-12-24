import { lazy, Suspense } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BroomGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { CleanupOverviewTab } from '../../components/cleanup/CleanupOverviewTab'

const CleanupHistoryTab = lazy(() =>
  import('../../components/cleanup/CleanupHistoryTab').then((m) => ({
    default: m.CleanupHistoryTab,
  })),
)
const DiskDockerTab = lazy(() =>
  import('../../components/cleanup/DiskDockerTab').then((m) => ({
    default: m.DiskDockerTab,
  })),
)

type CleanupTab = 'overview' | 'disk' | 'history'

const TABS: CleanupTab[] = ['overview', 'disk', 'history']

export const Route = createFileRoute('/settings/cleanup')({
  validateSearch: (search: Record<string, unknown>): { tab?: CleanupTab } => {
    const tab = TABS.find((x) => x === search.tab)
    return tab && tab !== 'overview' ? { tab } : {}
  },
  component: CleanupPage,
})

function CleanupPage() {
  const { t } = useTranslation('cleanup')
  const { tab = 'overview' } = Route.useSearch()

  return (
    <PageTemplate
      icon={<BroomGlassIcon size="1.4em" />}
      title={t('title')}
      description={t('description')}
      tabs={
        <nav
          aria-label={t('tabs.label')}
          className="flex gap-1 overflow-x-auto border-b border-border"
        >
          {TABS.map((id) => (
            <Link
              key={id}
              to="/settings/cleanup"
              search={id === 'overview' ? {} : { tab: id }}
              aria-current={tab === id ? 'page' : undefined}
              className={cn(
                '-mb-px flex shrink-0 items-center border-b-2 px-3 py-2 text-sm font-medium transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring/60',
                tab === id
                  ? 'border-state-accent text-foreground'
                  : 'border-transparent text-muted-foreground hover:text-foreground',
              )}
            >
              {t(`tabs.${id}`)}
            </Link>
          ))}
        </nav>
      }
    >
      <div className="pb-24">
        {tab === 'overview' ? <CleanupOverviewTab /> : null}
        <Suspense fallback={<Skeleton className="h-64 w-full" />}>
          {tab === 'disk' ? <DiskDockerTab /> : null}
          {tab === 'history' ? <CleanupHistoryTab /> : null}
        </Suspense>
      </div>
    </PageTemplate>
  )
}
