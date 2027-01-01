import { lazy, Suspense, useEffect, useState } from 'react'
import { DemoInstallState } from '@/components/demo/DemoInstallState'
import { isDemoFinalError } from '@/lib/apiError'
import { Display } from '@/components/ui/typography'
import { createFileRoute, useNavigate, useSearch } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArchiveGlassIcon,
  ClockGlassIcon,
  ServerGlassIcon,
  ShieldCheckGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Button } from '@/components/ui/button'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { LoadError } from '@/components/LoadError'
import { Skeleton } from '@/components/ui/skeleton'
import { PageBanner } from '../../components/PageBanner'
import { HelpLink } from '../../components/HelpLink'
import { LazyBackupsDiagram } from '../../components/banners/LazyDiagrams'
import { useBackupCoverageDays } from '../../queries/backupCoverage'
import {
  parseBackupTab,
  TODAY_ANCHORS,
  type BackupTab,
} from '../../components/backups/backupTabs'
import { restorableApps } from '../../components/backups/coverageHelpers'
import { NotBackedUpCard } from '../../components/backups/NotBackedUpCard'
import { FirstRunSetup } from '../../components/backups/FirstRunSetup'
import { OrphanedDataPanel } from '../../components/backups/OrphanedDataPanel'
import { OfflineDriveCard } from '../../components/backups/OfflineDriveCard'
import { TodayTab } from '../../components/backups/today/TodayTab'

const RestoreToNewServerWizard = lazy(() =>
  import('../../components/backups/RestoreToNewServerWizard').then((m) => ({
    default: m.RestoreToNewServerWizard,
  })),
)
const ProtectAllDialog = lazy(() =>
  import('../../components/backups/ProtectAllDialog').then((m) => ({
    default: m.ProtectAllDialog,
  })),
)
const DestinationsTab = lazy(() =>
  import('../../components/backups/DestinationsTab').then((m) => ({
    default: m.DestinationsTab,
  })),
)
const HistoryTab = lazy(() =>
  import('../../components/backups/HistoryTab').then((m) => ({
    default: m.HistoryTab,
  })),
)
const SettingsTab = lazy(() =>
  import('../../components/backups/SettingsTab').then((m) => ({
    default: m.SettingsTab,
  })),
)

export const Route = createFileRoute('/backups/')({
  validateSearch: (search: Record<string, unknown>): { tab?: BackupTab } => {
    const tab = parseBackupTab(search.tab)
    return tab && tab !== 'today' ? { tab } : {}
  },
  component: BackupsPage,
})

/** shouldPromptForBackupTarget is true only once targets loaded and none exist. */
export function shouldPromptForBackupTarget(
  targetsLoading: boolean,
  targetCount: number,
): boolean {
  return !targetsLoading && targetCount === 0
}

const TABS = [
  ['today', ShieldCheckGlassIcon],
  ['destinations', ServerGlassIcon],
  ['history', ClockGlassIcon],
  ['settings', ArchiveGlassIcon],
] as const

function useBackupTab() {
  const search: { tab?: unknown } = useSearch({ strict: false })
  const navigate = useNavigate()
  const tab = parseBackupTab(search.tab) ?? 'today'
  const setTab = (next: BackupTab) => {
    void navigate({
      to: '/backups',
      search: next === 'today' ? {} : { tab: next },
    })
  }
  // Anchor links from other tabs point at content that lives on Today.
  useEffect(() => {
    const onHash = () => {
      const id = window.location.hash.slice(1)
      if (TODAY_ANCHORS.some((a) => a === id)) {
        void navigate({ to: '/backups', search: {}, hash: id })
      }
    }
    window.addEventListener('hashchange', onHash)
    return () => {
      window.removeEventListener('hashchange', onHash)
    }
  }, [navigate])
  return { tab, setTab }
}

function BackupsPage() {
  const { t } = useTranslation([
    'backups',
    'backupOffServer',
    'backupOrphans',
    'backupsToday',
  ])
  const coverage = useBackupCoverageDays()
  const { tab, setTab } = useBackupTab()
  const [protectOpen, setProtectOpen] = useState(false)
  // Stays mounted once opened so the close animation runs.
  const [protectSeen, setProtectSeen] = useState(false)
  if (protectOpen && !protectSeen) setProtectSeen(true)
  const [restoreOpen, setRestoreOpen] = useState(false)
  const [restoreSeen, setRestoreSeen] = useState(false)
  if (restoreOpen && !restoreSeen) setRestoreSeen(true)
  const data = coverage.data
  const firstRun = data !== undefined && data.targets.length === 0
  const apps = restorableApps(data?.resources ?? [])
  const protect = () => {
    setProtectOpen(true)
  }

  const actions = (
    <>
      <HelpLink path="/backups-and-storage" label={t('page.helpLabel')} />
      {apps.length > 0 ? (
        <Button
          size="sm"
          variant="outline"
          onClick={() => {
            setRestoreOpen(true)
          }}
        >
          {t('newServer.open')}
        </Button>
      ) : null}
    </>
  )

  return (
    <PageTemplate
      title={t('page.title')}
      description={t('page.description')}
      actions={firstRun ? undefined : actions}
      banner={
        firstRun ? (
          <PageBanner
            icon={<UploadGlassIcon size="1.4em" />}
            titleKey="backups:page.title"
            descriptionKey="backups:banner.description"
            action={actions}
            illustration={<LazyBackupsDiagram size="hero" />}
            size="hero"
          />
        ) : undefined
      }
      tabs={
        data && !firstRun ? (
          <SegmentedControl
            aria-label={t('backupsToday:tabs.label')}
            value={tab}
            onValueChange={setTab}
            className="max-sm:w-full max-sm:[&_label]:px-1 max-sm:[&_label]:text-xs"
            options={TABS.map(([value, Icon]) => ({
              value,
              label: t(`backupsToday:tabs.${value}`),
              icon: (
                <Icon className="size-4 max-sm:hidden" aria-hidden="true" />
              ),
            }))}
          />
        ) : undefined
      }
    >
      {coverage.isError && isDemoFinalError(coverage.error) ? (
        <DemoInstallState />
      ) : coverage.isError ? (
        <LoadError
          error={coverage.error}
          onRetry={() => void coverage.refetch()}
        />
      ) : !data ? (
        <div className="space-y-3" aria-busy="true">
          <Skeleton className="h-28 w-full" />
          <Skeleton className="h-40 w-full" />
        </div>
      ) : firstRun && tab !== 'destinations' ? (
        <>
          <Display as="h2" size="section" id="readiness-title">
            {t('readiness.title')}
          </Display>
          <FirstRunSetup unprotected={data.summary.total} />
          <NotBackedUpCard coverage={data} onProtectAll={protect} />
          <OfflineDriveCard />
          <OrphanedDataPanel />
        </>
      ) : tab === 'today' ? (
        <TodayTab
          data={data}
          onNeedTarget={protect}
          onSettings={() => {
            setTab('settings')
          }}
        />
      ) : (
        <Suspense fallback={<Skeleton className="h-40 w-full" />}>
          {tab === 'destinations' ? <DestinationsTab data={data} /> : null}
          {tab === 'history' ? (
            <HistoryTab data={data} onProtect={protect} />
          ) : null}
          {tab === 'settings' ? (
            <SettingsTab data={data} onProtectAll={protect} />
          ) : null}
        </Suspense>
      )}

      {data && restoreSeen ? (
        <Suspense fallback={null}>
          <RestoreToNewServerWizard
            apps={apps}
            open={restoreOpen}
            onOpenChange={setRestoreOpen}
          />
        </Suspense>
      ) : null}

      {data && protectSeen ? (
        <Suspense fallback={null}>
          <ProtectAllDialog
            open={protectOpen}
            onOpenChange={setProtectOpen}
            targets={data.targets}
            defaults={data.defaults}
            scratchCount={data.summary.scratch}
          />
        </Suspense>
      ) : null}
    </PageTemplate>
  )
}
