// DEV only: preview policy reads and the gate password reveal and rotate answers.
import type { AreaRead } from './noFixture'
import { NO_FIXTURE } from './noFixture'
import type { ScenarioData } from './scenarios'

export const DEV_PREVIEW_GATE_PASSWORD = 'dev-preview-xxxx'

const STEP_UP_OPTIONS = {
  methods: ['password'],
  code_required: false,
  policy: 'step_up',
  grant_ttl_seconds: 300,
  hide_after_seconds: 30,
}

const POLICY_PATH = /^\/api\/v1\/apps\/([^/]+)\/preview-policy$/
const GIT_PATH = /^\/api\/v1\/apps\/([^/]+)\/git-source$/

// The first app has a generated gate password, the second an operator set one.
function gateKind(
  data: ScenarioData,
  name: string,
): 'generated' | 'custom' | '' {
  if (data.apps[0]?.name === name) return 'generated'
  if (data.apps[1]?.name === name) return 'custom'
  return ''
}

function policyFor(kind: 'generated' | 'custom') {
  return {
    on_limit: 'evict_oldest',
    allow_fork_previews: false,
    ttl_hours: 0,
    effective_ttl_hours: 168,
    max_per_app: 10,
    live_count: 1,
    max_total: 0,
    live_total: 1,
    max_previews: 0,
    memory_limit: '',
    cpu_limit: 0,
    effective_memory: '256Mi',
    effective_cpu: 0.25,
    idle_sleep_minutes: 0,
    effective_idle_sleep_minutes: 30,
    database_strategy: 'none',
    seed_database: '',
    allow_fork_secrets: false,
    gate_basic_auth: true,
    gate_username: 'preview',
    gate_password_set: true,
    gate_generated: kind === 'generated',
    allow_indexing: false,
    migrate_command: '',
    migrate_timeout_seconds: 0,
    effective_migrate_timeout_seconds: 300,
    image_tag_template: '',
    exclude_services: [],
    require_label: '',
    target_branches: [],
    head_include: [],
    head_exclude: [],
    require_labels: [],
  }
}

export const previewGateRead: AreaRead = (data, url) => {
  if (url.pathname === '/api/v1/auth/step-up') return STEP_UP_OPTIONS
  const policy = POLICY_PATH.exec(url.pathname)
  const git = GIT_PATH.exec(url.pathname)
  const name = decodeURIComponent((policy ?? git)?.[1] ?? '')
  const kind = name ? gateKind(data, name) : ''
  if (!kind) return NO_FIXTURE
  if (policy) return policyFor(kind)
  return {
    app_name: name,
    repo_url: 'https://github.com/example/storefront',
    branch: 'main',
    build_type: 'dockerfile',
    preview_enabled: true,
    connection: { provider: 'github' },
  }
}
