import { lazy, Suspense, useState } from 'react'
import { DemoInstallState } from '@/components/demo/DemoInstallState'
import { isDemoFinalError } from '@/lib/apiError'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon, UploadGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Button } from '@/components/ui/button'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { BackupsEmptyState } from '../../components/empty/BackupsEmptyState'
import { PageBanner } from '../../components/PageBanner'
import { HelpLink } from '../../components/HelpLink'
import { LazyBackupsDiagram } from '../../components/banners/LazyDiagrams'
import { Skeleton } from '@/components/ui/skeleton'
import { useBackupCoverage } from '../../queries/backupCoverage'
import { CoverageList } from '../../components/backups/CoverageList'
import { restorableApps } from '../../components/backups/coverageHelpers'
import { CoverageSummary } from '../../components/backups/CoverageSummary'
import { PostureCard } from '../../components/backups/PostureCard'
import { RestoreProofStrip } from '../../components/backups/RestoreProofStrip'
import { DrillTimeline } from '../../components/backups/DrillTimeline'
import { NotBackedUpCard } from '../../components/backups/NotBackedUpCard'
import { FirstRunSetup } from '../../components/backups/FirstRunSetup'
import { OrphanedDataPanel } from '../../components/backups/OrphanedDataPanel'
import { RecentActivity } from '../../components/backups/RecentActivity'
import { SameDiskBanner } from '../../components/backups/SameDiskBanner'
import { StorageSafetyCard } from '../../components/backups/StorageSafetyCard'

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
const ReadinessSection = lazy(() =>
  import('../../components/backups/ReadinessSection').then((m) => ({
    default: m.ReadinessSection,
  })),
)
const CopyPlacesSection = lazy(() =>
  import('../../components/backups/CopyPlacesSection').then((m) => ({
    default: m.CopyPlacesSection,
  })),
)

export const Route = createFileRoute('/backups/')({
  component: BackupsPage,
})

/** shouldPromptForBackupTarget is true only once targets loaded and none exist. */
export function shouldPromptForBackupTarget(
  targetsLoading: boolean,
  targetCount: number,
): boolean {
  return !targetsLoading && targetCount === 0
}

function BackupsPage() {
  const { t } = useTranslation(['backups', 'backupOffServer'])
  const coverage = useBackupCoverage()
  const [protectOpen, setProtectOpen] = useState(false)
  // Stays mounted once opened so the close animation runs.
  const [protectSeen, setProtectSeen] = useState(false)
  if (protectOpen && !protectSeen) setProtectSeen(true)
  const [restoreOpen, setRestoreOpen] = useState(false)
  const [restoreSeen, setRestoreSeen] = useState(false)
  if (restoreOpen && !restoreSeen) setRestoreSeen(true)
  const data = coverage.data
  const hasTargets = (data?.targets.length ?? 0) > 0
  const isEmpty =
    data !== undefined && (!hasTargets || data.resources.length === 0)
  const size = isEmpty ? 'hero' : 'compact'
  const canProtect = hasTargets && (data?.summary.unprotected ?? 0) > 0

  return (
    <PageTemplate
      title={t('page.title')}
      description={t('page.description')}
      banner={
        <PageBanner
          icon={<UploadGlassIcon size="1.4em" />}
          titleKey="backups:page.title"
          descriptionKey={
            isEmpty ? 'backups:banner.description' : 'backups:page.description'
          }
          action={
            <>
              <HelpLink
                path="/backups-and-storage"
                label={t('page.helpLabel')}
              />
              {restorableApps(data?.resources ?? []).length > 0 ? (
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
              {canProtect ? (
                <Button
                  size="sm"
                  onClick={() => {
                    setProtectOpen(true)
                  }}
                >
                  <ShieldCheckGlassIcon size="1.4em" />
                  {t('summary.protectEverything')}
                </Button>
              ) : null}
            </>
          }
          illustration={<LazyBackupsDiagram size={size} />}
          size={size}
        />
      }
    >
      {coverage.isError && isDemoFinalError(coverage.error) ? (
        <DemoInstallState />
      ) : coverage.isError ? (
        <Alert variant="destructive">
          <AlertDescription className="space-y-2">
            <p>{t('page.loadFailed', { error: coverage.error.message })}</p>
            <p>{t('page.loadFailedHint')}</p>
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                void coverage.refetch()
              }}
            >
              {t('page.retry')}
            </Button>
          </AlertDescription>
        </Alert>
      ) : !data ? (
        <div className="space-y-3" aria-busy="true">
          <Skeleton className="h-28 w-full" />
          <Skeleton className="h-40 w-full" />
        </div>
      ) : data.targets.length === 0 ? (
        <>
          <FirstRunSetup unprotected={data.summary.total} />
          <NotBackedUpCard
            coverage={data}
            onProtectAll={() => {
              setProtectOpen(true)
            }}
          />
        </>
      ) : (
        <>
          <SameDiskBanner targets={data.targets} sameDisk={data.same_disk} />
          <NotBackedUpCard
            coverage={data}
            onProtectAll={() => {
              setProtectOpen(true)
            }}
          />
          {data.repository_problems?.map((problem) => (
            <Alert key={problem.target_id} variant="destructive">
              <AlertDescription>
                {t('repositoryCheckFailed', {
                  name:
                    data.targets.find(
                      (target) => target.id === problem.target_id,
                    )?.name ?? problem.target_id,
                  error: problem.error,
                })}
              </AlertDescription>
            </Alert>
          ))}
          {data.resources.length === 0 ? (
            <BackupsEmptyState total={data.resources.length} />
          ) : null}
          {isEmpty ? null : <RestoreProofStrip rows={data.resources} />}
          {isEmpty ? null : (
            <CoverageSummary summary={data.summary} showAction={false} />
          )}
          {isEmpty ? null : <PostureCard />}
          {isEmpty ? null : (
            <Suspense fallback={<Skeleton className="h-24 w-full" />}>
              <CopyPlacesSection rows={data.resources} targets={data.targets} />
            </Suspense>
          )}
          {isEmpty ? null : (
            <Suspense fallback={<Skeleton className="h-24 w-full" />}>
              <ReadinessSection />
            </Suspense>
          )}
          {isEmpty ? null : (
            <CoverageList
              rows={data.resources}
              targets={data.targets}
              onNeedTarget={() => {
                setProtectOpen(true)
              }}
            />
          )}
          <div className="grid gap-4 md:grid-cols-2">
            <StorageSafetyCard encryption={data.encryption} />
            <DrillTimeline />
          </div>
        </>
      )}

      <OrphanedDataPanel />
      {data && data.targets.length > 0 ? <RecentActivity /> : null}

      {data && restoreSeen ? (
        <Suspense fallback={null}>
          <RestoreToNewServerWizard
            apps={restorableApps(data.resources)}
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
