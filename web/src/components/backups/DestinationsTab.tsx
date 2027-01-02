import { Link, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BackupProviderTile } from '@/components/BackupProviderTile'
import { BackupCopiesSection } from '@/components/BackupCopiesSection'
import { BackupTargetTable } from '@/components/BackupTargetTable'
import { CreateBackupTargetDialog } from '@/components/CreateBackupTargetDialog'
import { SetupStepHint } from '@/components/getStarted/SetupStepHint'
import { LocalBackupStatusStrip } from '@/components/LocalBackupStatusStrip'
import { PeerBackupCard } from '@/components/PeerBackupCard'
import { SettingsPanelGrid } from '@/components/settingsKit/settingsPage'
import { useAbilities } from '@/hooks/useAbilities'
import { useBackupTargetsOptional } from '../../queries/backupTargets'
import type { BackupCoverage } from '../../types/backupCoverage'
import { CopyPlacesSection } from './CopyPlacesSection'
import { HostConfig } from './HostConfig'
import { SameDiskBanner } from './SameDiskBanner'
import { TargetForecast } from './TargetForecast'
import { TargetHealthBadge } from './TargetHealthBadge'
import { resourcesOn } from './today/todayModel'
import { ClipReveal } from '@/components/ui/ClipReveal'

export function DestinationsTab({ data }: { data: BackupCoverage }) {
  const { t } = useTranslation('backupsToday')
  const details = useBackupTargetsOptional().data
  const { can } = useAbilities()
  const navigate = useNavigate()
  const onBackUpHere = can('write')
    ? () => void navigate({ to: '/backups' })
    : undefined
  return (
    <div className="space-y-4">
      <SameDiskBanner targets={data.targets} sameDisk={data.same_disk} />
      <SetupStepHint step="backup_target" />
      <div className="flex justify-end">
        <CreateBackupTargetDialog onBackUpHere={onBackUpHere} />
      </div>
      <ul className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
        {data.targets.map((target) => {
          const detail = details?.find((d) => d.id === target.id)
          return (
            <li
              key={target.id}
              className="space-y-2 rounded-lg border border-border bg-card p-3"
            >
              <div className="flex items-center gap-2">
                <BackupProviderTile
                  provider={detail?.provider ?? 'custom'}
                  endpoint={detail?.endpoint}
                  label={target.name}
                  size="sm"
                />
                <div className="min-w-0">
                  <h2 className="truncate text-sm font-semibold">
                    <ClipReveal text={target.name} />
                    {target.name}
                  </h2>
                  <p className="truncate text-xs text-muted-foreground">
                    <ClipReveal text={detail?.local_root ?? detail?.bucket} />
                    {detail?.local_root ?? detail?.bucket}
                  </p>
                </div>
              </div>
              <p className="text-sm">
                {t('map.holds', {
                  count: resourcesOn(data.resources, target.id),
                })}
              </p>
              <TargetHealthBadge targetId={target.id} />
              <Link
                to="/backups"
                search={{ tab: 'destinations' }}
                hash="targets"
                className="inline-block text-sm underline underline-offset-2"
              >
                {t('map.manage')}
              </Link>
            </li>
          )
        })}
      </ul>
      {details && details.length > 0 ? (
        <section id="targets" className="rounded-lg border border-border p-2">
          <BackupTargetTable targets={details} />
        </section>
      ) : null}
      <TargetForecast targets={data.targets} />
      <CopyPlacesSection rows={data.resources} targets={data.targets} />
      <SettingsPanelGrid>
        <LocalBackupStatusStrip />
        <HostConfig />
        {details && details.length > 1 ? (
          <BackupCopiesSection targets={details} />
        ) : null}
        <PeerBackupCard />
      </SettingsPanelGrid>
    </div>
  )
}

// ref: 19a465bd9f0b
