import {
  createFileRoute,
  type ErrorComponentProps,
} from '@tanstack/react-router'
import { DemoInstallState } from '@/components/demo/DemoInstallState'
import { isDemoFinalError } from '@/lib/apiError'
import { useTranslation } from 'react-i18next'
import { useSuspenseQuery } from '@tanstack/react-query'
import {
  ArchiveRestoreGlassIcon,
  ArrowUpGlassIcon,
  CalendarClockGlassIcon,
  ClockGlassIcon,
  GitTagGlassIcon,
  HealthCheckGlassIcon,
  MegaphoneGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '../../components/ui/alert'
import { Button } from '../../components/ui/button'
import {
  updatesQueryOptions,
  updateSettingsQueryOptions,
} from '../../queries/updates'
import { policyQueryOptions } from '../../queries/upgradeSchedule'
import { UpdateStatusHeader } from '../../components/settings/updates/UpdateStatusHeader'
import {
  ANNOUNCEMENTS_CARD_ID,
  AnnouncementsCard,
} from '../../components/announcements/AnnouncementsCard'
import { AutoUpdatesCard } from '../../components/settings/updates/AutoUpdatesCard'
import { Suspense, lazy } from 'react'
import { OpenedBody } from '../../components/settings/updates/OpenedBody'
import {
  ATTEMPTS_SECTION_ID,
  ROLLBACK_SECTION_ID,
  UPDATE_STATUS_ID,
} from '../../lib/updatesAnchors'
const HistoryBody = lazy(() =>
  import('../../components/settings/updates/UpdatesSectionBodies').then(
    (m) => ({ default: m.HistoryBody }),
  ),
)
const SkippedBody = lazy(() =>
  import('../../components/settings/updates/UpdatesSectionBodies').then(
    (m) => ({ default: m.SkippedBody }),
  ),
)
const ChecksBody = lazy(() =>
  import('../../components/settings/updates/UpdatesSectionBodies').then(
    (m) => ({ default: m.ChecksBody }),
  ),
)
const RestoreBody = lazy(() =>
  import('../../components/settings/updates/UpdatesSectionBodies').then(
    (m) => ({ default: m.RestoreBody }),
  ),
)
import { PageTemplate } from '@/components/shell/PageTemplate'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '../../components/settingsKit/settingsPage'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '../../components/settings/SettingsSkeletons'

export const Route = createFileRoute('/settings/updates')({
  loader: ({ context: { queryClient } }) => {
    // Not awaited: the card has its own loading and error states.
    void queryClient.prefetchQuery(policyQueryOptions())
    return Promise.all([
      queryClient.ensureQueryData(updatesQueryOptions()),
      queryClient.ensureQueryData(updateSettingsQueryOptions()),
    ])
  },
  component: UpdatesSettingsPage,
  pendingComponent: UpdatesSettingsSkeleton,
  errorComponent: UpdatesSettingsError,
})

function UpdatesSettingsSkeleton() {
  return (
    <div className="space-y-6" aria-hidden="true">
      <SettingsHeaderSkeleton />
      <SettingsCardSkeleton rows={1} />
      <SettingsCardSkeleton rows={2} rowVariant="status" />
    </div>
  )
}

function UpdatesSettingsError({ error, reset }: ErrorComponentProps) {
  const { t } = useTranslation(['updates', 'settingsSections'])
  if (isDemoFinalError(error)) return <DemoInstallState />
  return (
    <PageTemplate
      icon={<ArrowUpGlassIcon size="1.4em" />}
      title={t('page.title')}
      description={t('page.description')}
    >
      <Alert variant="destructive">
        <AlertTitle>{t('page.errorTitle')}</AlertTitle>
        <AlertDescription>
          <p>
            {t('page.errorBody', {
              message: error instanceof Error ? error.message : String(error),
            })}
          </p>
          <Button
            type="button"
            variant="outline"
            className="mt-3"
            onClick={reset}
          >
            {t('page.retry')}
          </Button>
        </AlertDescription>
      </Alert>
    </PageTemplate>
  )
}

function UpdatesSettingsPage() {
  const { data: status } = useSuspenseQuery(updatesQueryOptions())
  const { t } = useTranslation(['updates', 'settingsSections', 'announcements'])

  return (
    <PageTemplate
      icon={<ArrowUpGlassIcon size="1.4em" />}
      title={t('page.title')}
      description={t('page.description')}
    >
      <SettingsPage pageKey="settings-updates">
        <div className="space-y-3">
          <div id={UPDATE_STATUS_ID}>
            <UpdateStatusHeader initial={status} />
          </div>
          <SettingsPageIndex
            label={t('page.index', { ns: 'settingsSections' })}
          />
          <SettingsSectionList>
            <SettingsSection
              id={ATTEMPTS_SECTION_ID}
              icon={<ClockGlassIcon className="size-4" />}
              title={t('quick.more.history')}
              description={t('upgradeHistory.description')}
              summary={t('upgradeHistory.description')}
            >
              <OpenedBody>
                <Suspense fallback={<SettingsCardSkeleton />}>
                  <HistoryBody currentVersion={status.current_version} />
                </Suspense>
              </OpenedBody>
            </SettingsSection>
            <SettingsSection
              id="auto-updates"
              icon={<CalendarClockGlassIcon className="size-4" />}
              title={t('quick.title')}
            >
              <AutoUpdatesCard />
            </SettingsSection>
            <SettingsSection
              id="skipped-releases"
              icon={<GitTagGlassIcon className="size-4" />}
              title={t('skipped.title')}
              description={t('notes.title')}
              summary={t('notes.title')}
            >
              <OpenedBody>
                <Suspense fallback={<SettingsCardSkeleton />}>
                  <SkippedBody />
                </Suspense>
              </OpenedBody>
            </SettingsSection>
            <SettingsSection
              id="safety-checks"
              icon={<HealthCheckGlassIcon className="size-4" />}
              title={t('quick.more.checks')}
              description={t('preflight.cardDescription')}
              summary={t('preflight.cardDescription')}
            >
              <OpenedBody>
                <Suspense fallback={<SettingsCardSkeleton />}>
                  <ChecksBody />
                </Suspense>
              </OpenedBody>
            </SettingsSection>
            <SettingsSection
              id={ROLLBACK_SECTION_ID}
              icon={<ArchiveRestoreGlassIcon className="size-4" />}
              title={t('quick.more.restore')}
              description={t('restorePoints.description')}
              summary={t('restorePoints.description')}
            >
              <OpenedBody>
                <Suspense fallback={<SettingsCardSkeleton />}>
                  <RestoreBody />
                </Suspense>
              </OpenedBody>
            </SettingsSection>
            <SettingsSection
              id={ANNOUNCEMENTS_CARD_ID}
              icon={<MegaphoneGlassIcon className="size-4" />}
              title={t('card.title', { ns: 'announcements' })}
              summary={t('card.description', { ns: 'announcements' })}
            >
              <OpenedBody>
                <AnnouncementsCard />
              </OpenedBody>
            </SettingsSection>
          </SettingsSectionList>
        </div>
      </SettingsPage>
    </PageTemplate>
  )
}
