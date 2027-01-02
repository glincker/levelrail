// Wire types for the backup target resource, matching
// internal/api/backup_targets.go's backupTargetResource /
// createBackupTargetRequest exactly. Credentials (access_key_id,
// secret_access_key) are write-only, present on the create request and
// nowhere else: handleCreateBackupTarget's own doc comment is explicit
// that they are never echoed back, the same "a secret's value and a
// resource's other fields have different write (and read) paths"
// reasoning tokens.go's plaintext-once token establishes elsewhere.

export type CloudProvider = 'gdrive' | 'dropbox' | 'onedrive'

export type BackupProvider =
  | 'aws'
  | 'r2'
  | 'custom'
  | 'azure'
  | 'local'
  | 'webdav'
  | 'sftp'
  | 'share'
  | CloudProvider

export const BACKUP_PROVIDERS: BackupProvider[] = [
  'aws',
  'r2',
  'custom',
  'azure',
  'local',
  'webdav',
  'sftp',
  'share',
]

export interface BackupTarget {
  id: string
  name: string
  provider: BackupProvider
  // Omitted for aws (backupTargetResource's `omitempty` on Endpoint),
  // present for r2/custom.
  endpoint?: string
  region?: string
  bucket: string
  created_at: string
  // True when new database dumps to this target are age-sealed.
  encrypt_dumps: boolean
  // True when new volume backups are encrypted, deduplicated restic snapshots.
  incremental_volumes?: boolean
  // Read-only APP_BACKUP_LOCAL_ROOT, set for local targets only.
  local_root?: string
  // Pinned SSH host key of an sftp target (a public value).
  host_key?: string
  // Registered network share of a share target.
  share_id?: string
  // True when the key comes from a saved connection instead of this target.
  uses_connection?: boolean
  // Names that connection; omitted for callers who may not read it.
  connection_ref?: string
}

export interface BackupTargetEncryption {
  target_id: string
  enabled: boolean
  key_available: boolean
  recipient?: string
  key_stored_off_box: boolean
}

export interface CreateBackupTargetRequest {
  name: string
  provider: BackupProvider
  // Required for r2/custom, must be omitted for aws
  // (validateCreateBackupTargetRequest's own check).
  endpoint?: string
  region?: string
  bucket: string
  // Empty for the local type, which has no credentials.
  access_key_id: string
  secret_access_key: string
  // Omit to use the server default (on when a backup key exists).
  encrypt_dumps?: boolean
  incremental_volumes?: boolean
  // sftp only: send secret_access_key (password) or private_key, never both.
  private_key?: string
  private_key_passphrase?: string
  // webdav only: extra CA certificates to trust, write only.
  ca_bundle?: string
  // sftp only: the pinned server key, required.
  host_key?: string
  // share only: id of a registered network share; bucket is the folder in it.
  share_id?: string
  // Ref of a saved connection to take the key from; the key fields are then empty.
  use_connection?: string
}

// A saved connection whose key can feed a new target. No secret is ever included.
export interface ReusableConnection {
  ref: string
  label: string
  owner_label: string
  warnings: string[]
  preselected: boolean
}

export interface CompatibleConnections {
  mode: string
  candidates: ReusableConnection[]
  deep_link?: string
}

export interface SftpHostKeyScan {
  host_key: string
  key_type: string
  fingerprint: string
}
