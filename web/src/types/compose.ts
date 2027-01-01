// Wire shapes for compose stacks (internal/api/compose_stack.go,
// compose_revisions.go, compose_preview.go) and template manifests
// (internal/catalog/manifest.go).

import type {
  ComposeNextStep,
  ComposePortEntry,
  ComposeVerdict,
  ComposeVerdictItem,
} from './composeChoices'
import type { PublishedPort } from './publishedPort'

export type ComposePhase =
  'running' | 'progressing' | 'degraded' | 'failed' | 'stopped'

export interface ComposeStackService {
  key: string
  name: string
  image: string
  port?: number
  published_ports?: PublishedPort[]
  domains?: string[]
  depends_on?: string[]
  depends_on_healthy?: string[]
  volumes?: string[]
  replicas: number
  suspended?: boolean
  ready: 'True' | 'False' | 'Unknown'
  reason?: string
  message?: string
  since?: string
  /** A protected service refuses a deploy or rollback that changes it. */
  protected?: boolean
  protected_reason?: string
}

export interface ComposeStack {
  app_id: string
  phase: ComposePhase
  revision?: number
  deployed_at?: string
  source?: string
  template_id?: string
  profiles?: string[]
  services: ComposeStackService[]
}

export interface ComposeRevision {
  revision: number
  source: string
  template_id?: string
  profiles?: string[]
  created_by?: string
  created_at: string
  compose?: string
}

export interface ComposePreviewEnv {
  key: string
  value?: string
  secret?: boolean
  generated?: boolean
  required?: boolean
}

export interface ComposePreviewService {
  key: string
  image?: string
  build?: boolean
  port?: number
  domain?: string
  volumes?: string[]
  bind_mounts?: string[]
  env?: ComposePreviewEnv[]
  depends_on?: string[]
  depends_on_healthy?: string[]
  profiles?: string[]
  healthcheck?: string
  ports?: ComposePortEntry[]
}

export interface ComposePreview {
  valid: boolean
  errors?: string[]
  services: ComposePreviewService[]
  profiles?: string[]
  skipped_services?: string[]
  notices?: { level: 'note' | 'warning'; message: string }[]
  warnings?: string[]
  needs_root?: boolean
  verdict?: ComposeVerdict
  items?: ComposeVerdictItem[]
  next_steps?: ComposeNextStep[]
  findings?: ComposeFinding[]
}

export interface ComposeFinding {
  code: string
  service?: string
  message: string
  blocking: boolean
  fixes?: { id: string; label: string }[]
}

export interface ComposeDownResult {
  app_id: string
  removed: string[]
  teardown_pending?: string[]
  volumes_kept?: string[]
  volumes_removed?: string[]
  volume_errors?: string[]
}

export interface TemplateEnvPrompt {
  key: string
  label?: string
  description?: string
  default?: string
  generate?: 'password' | 'user' | 'hex' | 'base64'
  length?: number
  required?: boolean
  secret?: boolean
  type?: 'file'
  service?: string
  path?: string
  mode?: string
}

export interface TemplateDomainPrompt {
  service: string
  port: number
  description?: string
}

export interface TemplateManifest {
  id: string
  name: string
  description: string
  icon?: string
  category: string
  tags?: string[]
  documentation_url: string
  env?: TemplateEnvPrompt[]
  domains?: TemplateDomainPrompt[]
  healthcheck?: { service: string; port: number; path: string }
}

export interface TemplateInstallInput {
  name?: string
  env?: Record<string, string>
  domains?: Record<string, string>
  project_id?: string
  allow_platform_mismatch?: boolean
  protect?: { target_id?: string }
  node_id?: string
  managed_database?: boolean
  database_name?: string
  existing_database?: string
  mail?: { provider_id: string; from?: string }
  hold_setup?: boolean
}

// Mirrors internal/catalog's Access. password is only a default the project publishes.
export interface TemplateAccess {
  kind: 'first_visitor' | 'signup' | 'generated' | 'default' | 'logs' | 'none'
  service: string
  path?: string
  username?: string
  username_env?: string
  password_env?: string
  password?: string
  file?: string
  source: string
}

export interface TemplateMail {
  services: string[]
  env: Record<string, string>
  source: string
}

export interface TemplateManagedDatabase {
  engine: string
  version: string
  service: string
}

export type TemplateProtectStatus =
  | 'planned'
  | 'created'
  | 'gap'
  | 'denied'
  | 'failed'
  | 'not_covered'
  | 'pending_approval'

export interface TemplateProtectItem {
  kind: 'volume' | 'compose_database' | 'database' | 'host_directory'
  app: string
  name: string
  status: TemplateProtectStatus
  reason?: string
  approval_id?: string
}

export interface TemplateProtection {
  target?: {
    id: string
    name: string
    location: 'remote' | 'control_plane_host' | 'node_disk'
  }
  target_gap?: string
  items: TemplateProtectItem[] | null
  notes?: string[]
}

export interface TemplateInstallPlan {
  name: string
  protection: TemplateProtection
}
