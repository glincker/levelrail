import { createFileRoute } from '@tanstack/react-router'
import {
  ArchiveGlassIcon,
  CircleAlertGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  storageDestinationsQueryOptions,
  storageProvidersQueryOptions,
} from '../../queries/storage'
import { ApiError } from '../../lib/apiError'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { PageHeader } from '@/components/shell/PageHeader'
import { CreateStorageDestinationDialog } from '../../components/CreateStorageDestinationDialog'
import { CreateNodeStorageDestinationDialog } from '../../components/CreateNodeStorageDestinationDialog'
import { StorageDefaultsCard } from '../../components/StorageDefaultsCard'
import { StorageDestinationTable } from '../../components/StorageDestinationTable'
import { LogArchivePanel } from '../../components/LogArchivePanel'
import { BuildCacheCard } from '../../components/BuildCacheCard'
import { BuiltinStorageSection } from '../../components/storageBuckets/BuiltinStorageSection'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '../../components/settingsKit/settingsPage'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'

export const Route = createFileRoute('/settings/storage')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(storageProvidersQueryOptions()),
  component: StoragePage,
})

function StoragePage() {
  const { t } = useTranslation('settings')
  const { t: ts } = useTranslation('settingsSections')
  const destinations = useQuery({
    ...storageDestinationsQueryOptions(),
    retry: false,
  })
  const notConfigured =
    destinations.error instanceof ApiError && destinations.error.status === 501

  return (
    <div className="space-y-8">
      <div className="flex items-start gap-3">
        <div className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground">
          <UploadGlassIcon className="size-5" aria-hidden="true" />
        </div>
        <div className="min-w-0 flex-1">
          <PageHeader
            title={t('storagePage.title')}
            description={t('storagePage.description')}
            actions={
              notConfigured ? null : (
                <div className="flex flex-wrap gap-2">
                  <CreateNodeStorageDestinationDialog />
                  <CreateStorageDestinationDialog />
                </div>
              )
            }
          />
        </div>
      </div>

      <SettingsPage pageKey="settings-storage">
        <div className="space-y-3">
          <SettingsPageIndex label={ts('storagePage.sections.index')} />
          <SettingsSectionList>
            <BuiltinStorageSection />
            {notConfigured ? (
              <SettingsSection
                id="destinations"
                icon={<UploadGlassIcon size="1.4em" aria-hidden="true" />}
                title={ts('storagePage.sections.destinations.title')}
                summary={t('storagePage.notConfiguredTitle')}
                keywords={ts('storagePage.sections.destinations.keywords')}
              >
                <div className="p-4">
                  <Alert>
                    <AlertTitle>
                      {t('storagePage.notConfiguredTitle')}
                    </AlertTitle>
                    <AlertDescription>
                      {t('storagePage.notConfiguredBody')}
                    </AlertDescription>
                  </Alert>
                </div>
              </SettingsSection>
            ) : destinations.isError ? (
              <SettingsSection
                id="destinations"
                icon={<UploadGlassIcon size="1.4em" aria-hidden="true" />}
                title={ts('storagePage.sections.destinations.title')}
                summary={t('storagePage.loadErrorTitle')}
                keywords={ts('storagePage.sections.destinations.keywords')}
                attention={{ label: t('storagePage.loadErrorTitle') }}
              >
                <EmptyState
                  icon={
                    <CircleAlertGlassIcon className="size-6 text-tone-danger" />
                  }
                  title={t('storagePage.loadErrorTitle')}
                  description={destinations.error.message}
                  action={
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        void destinations.refetch()
                      }}
                    >
                      {t('storagePage.retry')}
                    </Button>
                  }
                />
              </SettingsSection>
            ) : destinations.data ? (
              <>
                <SettingsSection
                  id="destinations"
                  icon={<UploadGlassIcon size="1.4em" aria-hidden="true" />}
                  title={ts('storagePage.sections.destinations.title')}
                  description={ts(
                    'storagePage.sections.destinations.description',
                  )}
                  summary={ts('storagePage.sections.destinations.summary', {
                    count: destinations.data.length,
                  })}
                  keywords={ts('storagePage.sections.destinations.keywords')}
                  modified={destinations.data.length > 0}
                >
                  <div className="p-2">
                    <StorageDestinationTable
                      destinations={destinations.data}
                      action={<CreateStorageDestinationDialog />}
                    />
                  </div>
                </SettingsSection>
                <StorageDefaultsCard destinations={destinations.data} />
                <SettingsSection
                  id="log-archive"
                  icon={<ArchiveGlassIcon size="1.4em" aria-hidden="true" />}
                  title={t('storagePage.logArchiveTitle')}
                  description={t('storagePage.logArchiveBody')}
                  summary={ts('storagePage.sections.logArchive.summary')}
                  keywords={ts('storagePage.sections.logArchive.keywords')}
                >
                  <div className="p-4">
                    <LogArchivePanel appName="" />
                  </div>
                </SettingsSection>
                {/* BuildCacheCard is shared and keeps its own header, so it sits in a plain anchor section like other card-style rows. */}
                <section
                  id="build-cache"
                  className="scroll-mt-28 border-t border-border p-2"
                >
                  <BuildCacheCard appName="" />
                </section>
              </>
            ) : null}
          </SettingsSectionList>
        </div>
      </SettingsPage>
    </div>
  )
}
