// Wire types for GET/PUT /api/v1/apps/{name}/branch-deploys
// (internal/api/branch_deploys_handlers.go).

export type BranchDeployMode = 'off' | 'all' | 'patterns'

export type BranchDatabaseStrategy = 'none' | 'fresh' | 'seed'

// '' builds an uploaded folder the way the app itself is built.
export type FolderPreviewBuild = '' | 'dockerfile' | 'railpack' | 'static'

export type BranchDeployStatus = 'deploying' | 'active' | 'failed'

export interface BranchDeploySettings {
  mode: BranchDeployMode
  patterns: string[]
  production_branch: string
  idle_ttl_hours: number
  database_strategy?: BranchDatabaseStrategy
}

export interface BranchDatabase {
  source_key: string
  database_name: string
  engine: string
  status: string
  status_reason?: string
}

export interface BranchDeploy {
  // The git branch, or the preview's name when source is 'local'.
  branch: string
  source?: 'local'
  slug: string
  deploy_app_id: string
  url?: string
  domain?: string
  head_sha: string
  head_message?: string
  status: BranchDeployStatus
  status_reason?: string
  created_at: string
  updated_at: string
  expires_at?: string
  databases?: BranchDatabase[]
  // true when the databases could not be read: an empty list is not "none".
  databases_unknown?: boolean
}

export interface BranchDeploys {
  settings: BranchDeploySettings
  deploys: BranchDeploy[]
}

export interface BranchDeploySettingsUpdate {
  mode: BranchDeployMode
  patterns: string[]
  database_strategy?: BranchDatabaseStrategy
}
