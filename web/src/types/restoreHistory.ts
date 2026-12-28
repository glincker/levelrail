// Wire types for the restore history sub-resource of a database, matching
// internal/api/restore.go's restoreHistoryResource. One row per
// download-and-apply attempt against a given backup, the restore
// direction's counterpart to types/backupHistory.ts's BackupHistoryRecord.
//
// No object_key/size_bytes here, unlike BackupHistoryRecord: nothing is
// uploaded on a restore, so there is no equivalent byte count or object
// key to report, only which backup_history_id it restored from.

export type RestoreStatus = 'running' | 'succeeded' | 'failed' | 'canceled'

export interface RestoreHistoryRecord {
  id: string
  // database_name is set for a database restore, service_name/volume_name
  // for an app service volume restore instead, never both, mirroring
  // types/backupHistory.ts's BackupHistoryRecord's identical fields.
  database_name?: string
  service_name?: string
  volume_name?: string
  backup_history_id: string
  status: RestoreStatus
  error?: string
  started_at: string
  finished_at?: string
}

export interface TriggerRestoreRequest {
  backup_id: string
  /** Backs up the current data first; a failed backup leaves the database untouched. */
  safety_backup?: boolean
  /** Databases of the backup to restore; absent restores all of them. */
  databases?: string[]
  /** Stops the apps that use the database while restoring, then starts them again. */
  pause_apps?: boolean
}

export interface TriggerVolumeRestoreRequest extends TriggerRestoreRequest {
  /** Confirms losing the live files in paths the backup left out. */
  accept_excluded?: boolean
}
