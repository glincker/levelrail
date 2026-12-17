import { createFileRoute } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { UploadGlassIcon } from '@thesvg/ui-react'
import { backupTargetListQueryOptions } from '../../queries/backupTargets'
import { BackupTargetTable } from '../../components/BackupTargetTable'
import { LocalBackupStatusStrip } from '../../components/LocalBackupStatusStrip'
import { BackupCopiesSection } from '../../components/BackupCopiesSection'
import { PeerBackupCard } from '../../components/PeerBackupCard'
import { CreateBackupTargetDialog } from '../../components/CreateBackupTargetDialog'
import { R2BackupTargetDialog } from '../../components/R2BackupTargetDialog'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { SetupStepHint } from '@/components/getStarted/SetupStepHint'
import { BackupTargetsRail } from '../../components/settings/SettingsRails'
import { SettingsPageTitle } from '../../components/settings/SettingsPageTitle'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '../../components/settingsKit/settingsPage'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'

// Account-level: a backup target can back up more than one database, so
// it lives here. Triggering a backup and its history live on the owning
// database's page (components/BackupsSection.tsx), not this one.
export const Route = createFileRoute('/settings/backup-targets')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(backupTargetListQueryOptions()),
  component: BackupTargetsPage,
  pendingComponent: BackupTargetsPending,
})

function BackupTargetsPage() {
  const { t } = useTranslation('settings')
  const { t: ts } = useTranslation('settingsSections')
  const { data: targets } = useSuspenseQuery(backupTargetListQueryOptions())

  return (
    <PageTemplate
      icon={<UploadGlassIcon size="1.4em" />}
      eyebrow={t('backupTargetsPage.eyebrow')}
      title={t('backupTargetsPage.title')}
      description={t('backupTargetsPage.description')}
      helpPath="/backups-and-storage"
      helpLabel={t('backupTargetsPage.help')}
      status={
        <Badge variant={targets.length > 0 ? 'success' : 'warning'}>
          {t('backupTargetsPage.count', { count: targets.length })}
        </Badge>
      }
      actions={
        <>
          <R2BackupTargetDialog />
          <CreateBackupTargetDialog />
        </>
      }
      aside={<BackupTargetsRail targets={targets} />}
      asideLabel={t('backupTargetsPage.rail.label')}
      banners={
        targets.length === 0 ? (
          <Banner variant="warning" title={t('backupTargetsPage.banner.title')}>
            {t('backupTargetsPage.banner.body')}
          </Banner>
        ) : null
      }
    >
      <SetupStepHint step="backup_target" />
      <SettingsPage pageKey="settings-backup-targets">
        <div className="space-y-3">
          <SettingsPageIndex label={ts('backupTargetsPage.sections.index')} />
          <SettingsSectionList>
            <SettingsSection
              id="targets"
              icon={<UploadGlassIcon size="1.4em" aria-hidden="true" />}
              title={ts('backupTargetsPage.sections.targets.title')}
              description={ts('backupTargetsPage.sections.targets.description')}
              summary={t('backupTargetsPage.count', { count: targets.length })}
              keywords={ts('backupTargetsPage.sections.targets.keywords')}
              modified={targets.length > 0}
              attention={
                targets.length === 0
                  ? { label: t('backupTargetsPage.banner.title') }
                  : undefined
              }
            >
              <div className="p-2">
                <BackupTargetTable
                  targets={targets}
                  action={<CreateBackupTargetDialog />}
                />
              </div>
            </SettingsSection>
            <LocalBackupStatusStrip />
            {targets.length > 1 ? (
              <BackupCopiesSection targets={targets} />
            ) : null}
            <PeerBackupCard />
          </SettingsSectionList>
        </div>
      </SettingsPage>
    </PageTemplate>
  )
}

// Matches BackupTargetTable's 5-column shape so the skeleton doesn't
// jump when real rows swap in.
function BackupTargetsPending() {
  return (
    <div className="space-y-6">
      <SettingsPageTitle id="backup-targets" />
      <TableSkeleton columnCount={5} />
    </div>
  )
}
