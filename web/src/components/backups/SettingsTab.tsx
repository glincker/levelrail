import { HostConfig } from './HostConfig'
import { NotBackedUpCard } from './NotBackedUpCard'
import { OfflineDriveCard } from './OfflineDriveCard'
import { OrphanedDataPanel } from './OrphanedDataPanel'
import { ReadinessSection } from './ReadinessSection'
import { StorageSafetyCard } from './StorageSafetyCard'
import type { BackupCoverage } from '../../types/backupCoverage'

export function SettingsTab({
  data,
  onProtectAll,
}: {
  data: BackupCoverage
  onProtectAll: () => void
}) {
  return (
    <div className="space-y-4">
      <NotBackedUpCard coverage={data} onProtectAll={onProtectAll} />
      <ReadinessSection />
      <StorageSafetyCard encryption={data.encryption} />
      <HostConfig />
      <OfflineDriveCard />
      <OrphanedDataPanel />
    </div>
  )
}

// ref: 612fe74905f2
