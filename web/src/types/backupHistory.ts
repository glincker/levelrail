// Wire types for the backup history sub-resource of a database, matching
// internal/api/backups.go's backupHistoryResource. One row per dump-and-
// upload attempt against a given target, not the destination itself
// (that's types/backupTarget.ts's BackupTarget).
//
// object_key/size_bytes are typed optional even though a finished record
// always carries both: the POST trigger response (handleTriggerBackup's
// own 202 body) is a placeholder row with status "running", written
// before the dump or upload has happened, so neither field exists on the
// wire yet at that point, the same "not filled in until later" shape
// finished_at already has for that same placeholder.

export type BackupStatus = 'running' | 'succeeded' | 'failed' | 'canceled'

export type BackupResourceKind = 'database' | 'volume'

export interface BackupHistoryRecord {
  id: string
  // resource_kind is always present: which of database_name or
  // service_name/volume_name below actually identifies this row. Read by
  // routes/backups/index.tsx (the instance-wide list, which aggregates
  // both kinds); a per-resource page already knows its own kind from
  // context and can ignore this field.
  resource_kind: BackupResourceKind
  // database_name is set for a database backup, service_name/volume_name
  // for an app service volume backup (internal/api/app_volume_backups.go)
  // instead, never both: the two identity shapes are mutually exclusive.
  database_name?: string
  service_name?: string
  volume_name?: string
  target_id: string
  object_key?: string
  size_bytes?: number
  // shrunk_percent is set when this backup is far smaller than the earlier ones.
  shrunk_percent?: number
  // true when a succeeded volume backup held no files.
  empty?: boolean
  status: BackupStatus
  error?: string
  // set by the server on a failed attempt
  failure_kind?: string
  guidance?: string
  started_at: string
  finished_at?: string
  // "zstd+age" for an encrypted object, absent for a raw legacy one.
  codec?: string
  // true when the backup is kept forever: retention and delete skip it.
  pinned?: boolean
  // Logical databases held; absent on a SQL engine means main database only.
  contents?: BackupContent[]
}

export interface BackupContent {
  database: string
  main: boolean
  bytes: number
  logins: number
}

export interface TriggerBackupRequest {
  target_id: string
}
