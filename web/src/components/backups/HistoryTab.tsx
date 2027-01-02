import { DrillTimeline } from './DrillTimeline'
import { RecentActivity } from './RecentActivity'
import { RestoreProofStrip } from './RestoreProofStrip'
import type { BackupCoverage } from '../../types/backupCoverage'

export function HistoryTab({
  data,
  onProtect,
}: {
  data: BackupCoverage
  onProtect: () => void
}) {
  return (
    <div className="space-y-4">
      {data.resources.length > 0 ? (
        <RestoreProofStrip
          rows={data.resources}
          summary={data.summary}
          onProtect={onProtect}
        />
      ) : null}
      <DrillTimeline />
      <RecentActivity />
    </div>
  )
}

// ref: 1c2cc42e0f1b
