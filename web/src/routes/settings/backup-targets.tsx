import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useAbilities } from '../../hooks/useAbilities'
import { UploadGlassIcon } from '@thesvg/ui-react'
import { backupTargetListQueryOptions } from '../../queries/backupTargets'
import { BackupTargetTable } from '../../components/BackupTargetTable'
import { TargetForecast } from '../../components/backups/TargetForecast'
import { HostConfig } from '../../components/backups/HostConfig'
import { LocalBackupStatusStrip } from '../../components/LocalBackupStatusStrip'
import { BackupCopiesSection } from '../../components/BackupCopiesSection'
import { PeerBackupCard } from '../../components/PeerBackupCard'
import { CreateBackupTargetDialog } from '../../components/CreateBackupTargetDialog'
import { ConnectCloudDriveDialog } from '../../components/backups/ConnectCloudDriveDialog'
import { R2BackupTargetDialog } from '../../components/R2BackupTargetDialog'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { SetupStepHint } from '@/components/getStarted/SetupStepHint'
import { BackupTargetsRail } from '../../components/settings/SettingsRails'
import { SettingsPageTitle } from '../../components/settings/SettingsPageTitle'
import { SettingsPanelGrid } from '../../components/settingsKit/settingsPage'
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
  const { can } = useAbilities()
  const navigate = useNavigate()
  // Schedules are set from the backups page; no flow takes a preselected target.
  const onBackUpHere = can('write')
    ? () => void navigate({ to: '/backups' })
    : undefined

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
          <ConnectCloudDriveDialog />
          <CreateBackupTargetDialog onBackUpHere={onBackUpHere} />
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
      <SettingsPanelGrid>
        <SettingsSection
          id="targets"
          className="@4xl:col-span-2"
          icon={<UploadGlassIcon size="1.4em" aria-hidden="true" />}
          title={ts('backupTargetsPage.sections.targets.title')}
          info={ts('backupTargetsPage.sections.targets.description')}
          description={t('backupTargetsPage.count', {
            count: targets.length,
          })}
          attention={
            targets.length === 0
              ? { label: t('backupTargetsPage.banner.title') }
              : undefined
          }
        >
          <div className="p-2">
            <BackupTargetTable
              targets={targets}
              action={<CreateBackupTargetDialog onBackUpHere={onBackUpHere} />}
            />
          </div>
        </SettingsSection>
        <LocalBackupStatusStrip />
        <HostConfig />
        {targets.length > 0 ? <TargetForecast targets={targets} /> : null}
        {targets.length > 1 ? <BackupCopiesSection targets={targets} /> : null}
        <PeerBackupCard />
      </SettingsPanelGrid>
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
