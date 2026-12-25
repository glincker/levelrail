// Wire types of internal/api/tracking.go and internal/api/app_tracking.go. No response carries an API key.

export interface TrackingProvider {
  key: string
  name: string
  default_base_url?: string
  key_url: string
  scopes: string
  /** False for a provider that only records deploys. */
  projects: boolean
  errors: boolean
  beta: boolean
}

export interface TrackingConnection {
  id: string
  name: string
  provider: string
  base_url: string
  org?: string
  team?: string
  shared: boolean
  apps: string[] | null
  created_at: string
  last_checked_at?: string
  last_error?: string
}

export interface TrackingSuggestion {
  provider: string
  app: string
  base_url: string
}

export interface TrackingConnections {
  connections: TrackingConnection[] | null
  providers: TrackingProvider[] | null
  suggestions: TrackingSuggestion[] | null
}

export interface CreateTrackingConnectionRequest {
  name: string
  provider: string
  base_url: string
  org: string
  team: string
  api_key: string
  shared: boolean
}

export interface TrackingProject {
  id: string
  slug: string
  name: string
  url?: string
}

export interface TrackingRelease {
  deploy_id: string
  version: string
  status: 'sent' | 'failed'
  error?: string
  /** Absent until the server answered, which is not the same as zero. */
  new_errors?: number
  finished_at: string
  checked_at?: string
}

export interface AppTrackingLink {
  id: string
  provider: string
  provider_name: string
  connection: string
  project_name?: string
  project_url?: string
  sends_events: boolean
  event_checked_at?: string
  event_error?: string
  releases: TrackingRelease[] | null
}

export interface AppTrackingChoice {
  id: string
  name: string
  provider: string
  provider_name: string
  projects: boolean
}

export interface AppTracking {
  links: AppTrackingLink[] | null
  connections: AppTrackingChoice[] | null
  /** An instance admin, who may also pick an existing project. */
  can_manage: boolean
}

// ref: 5a5f57117e44
