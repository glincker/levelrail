// DEV only: answers every API call of the onboarding preview locally, reads and writes alike.
import { SAMPLE_TEMPLATE_ID } from '../lib/firstApp'
import type { ImportAnalysis } from '../queries/importAnalyze'
import type { MeOnboarding } from '../queries/meOnboarding'
import type { OAuthProviderSettings } from '../queries/oauth'
import type { RepoPreview } from '../queries/repoPreview'
import type { FieldDescriptor } from '../types/fieldDescriptor'
import { BRAND, createScenarioFetch, json } from './interceptor'
import { DEV_USERNAME, buildScenario } from './fixtures/scenarios'
import type { PreviewScene } from './onboardingPreview'
import {
  PREVIEW_DOCTOR,
  PREVIEW_MARKETPLACE,
  PREVIEW_ROLES,
  cliToken,
} from './onboardingPreviewData'
import { createPreviewStore } from './onboardingPreviewStore'

const DEPLOY_MS = 5000
const PAIRING_MS = 300_000
// Long enough to see the command before the preview pretends it was run.
const PAIRED_AFTER_MS = 8000
const REPO = 'https://github.com/example/storefront'

const ANALYSIS: ImportAnalysis = {
  repo_url: REPO,
  branch: 'main',
  monorepo: false,
  name: { value: 'storefront', evidence: 'package.json name' },
  stack: { runtime: 'node', framework: 'Next.js', evidence: 'package.json' },
  build: { type: 'railpack', evidence: 'package.json', alternatives: [] },
  port: { value: 3000, evidence: 'Next.js default' },
  health: { value: '/', evidence: 'Next.js serves the root path' },
  memory: { bytes: 536_870_912, evidence: 'Next.js default' },
  domain: { value: 'storefront.example.com', evidence: 'apps domain' },
  env: [],
  databases: [],
  warnings: [],
  files_read: 12,
  tree_truncated: false,
}

const REPO_PREVIEW: RepoPreview = {
  kind: 'public',
  host: 'github.com',
  repo_url: REPO,
  owner: 'example',
  name: 'storefront',
  description: 'A small shop front.',
  default_branch: 'main',
  branches: ['main'],
  visibility: 'public',
  languages: [{ name: 'TypeScript', percent: 100 }],
  analysis: ANALYSIS,
}

const backupField = (
  id: string,
  key: string,
  providers?: string[],
  secret = false,
): FieldDescriptor => ({
  id,
  key,
  type: secret ? 'secret' : 'string',
  label_key: `backups:fields.backupTarget.${id}.label`,
  help_key: `backups:fields.backupTarget.${id}.help`,
  required: id !== 's3.region' && id !== 's3.endpoint',
  secret,
  ...(providers
    ? { show_when: [{ field: 'provider', equals: providers }] }
    : {}),
  doc: '',
})
const S3 = ['aws', 'r2', 'custom']
const BACKUP_FIELDS: FieldDescriptor[] = [
  backupField('name', 'name'),
  backupField('s3.bucket', 'bucket', S3),
  backupField('s3.region', 'region', S3),
  backupField('s3.endpoint', 'endpoint', ['r2', 'custom']),
  backupField('s3.access_key_id', 'access_key_id', S3),
  backupField('s3.secret_access_key', 'secret_access_key', S3, true),
]

const OAUTH_PROVIDERS = ['github', 'google', 'gitlab', 'microsoft', 'oidc'].map(
  (provider): OAuthProviderSettings => ({
    provider,
    enabled: false,
    has_client_secret: false,
  }),
)

// Reads the shared fixtures leave out, so every optional step shows its real form.
const READS: Record<string, unknown> = {
  '/api/v1/system/doctor': PREVIEW_DOCTOR,
  '/api/v1/plugin-marketplace': PREVIEW_MARKETPLACE,
  '/api/v1/roles': PREVIEW_ROLES,
  '/api/v1/dev-mode': { enabled: false, experimental: ['plugins'] },
  '/api/v1/migration/adopt/discovery': { candidates: [], managed_excluded: 0 },
  '/api/v1/backup-targets/field-descriptors': {
    name: 'backup-targets',
    fields: BACKUP_FIELDS,
  },
}

/** createPreviewFetch never reaches a server for /api: unknown reads answer 404 and unknown writes do nothing. */
export function createPreviewFetch(
  scene: PreviewScene,
  base: typeof fetch,
): typeof fetch {
  const data = buildScenario('empty')
  const template = buildScenario('single').apps[0]
  const scenario = createScenarioFetch({
    scenario: 'empty',
    data,
    base,
    onMutation: () => undefined,
  })
  let me: MeOnboarding = {
    state: 'in_progress',
    current_step: scene.step,
    flow_version: 1,
    enabled: true,
    auto_open: true,
  }
  const saved = createPreviewStore(OAUTH_PROVIDERS, scene.mail)
  let pairedAt: number | undefined
  const started = new Map<string, number>()
  if (scene.run.app) started.set(scene.run.app.name, 0)
  const apps = () =>
    [...started].map(([name, at]) => ({
      ...template,
      name,
      domains: [],
      status:
        Date.now() - at > DEPLOY_MS
          ? { label: 'Running', variant: 'success' }
          : { label: 'Starting', variant: 'muted' },
    }))

  return async (input, init) => {
    const url = new URL(
      input instanceof Request ? input.url : String(input),
      window.location.origin,
    )
    const path = url.pathname
    if (url.origin !== window.location.origin || !path.startsWith('/api/'))
      return base(input, init)
    const method = (
      init?.method ?? (input instanceof Request ? input.method : 'GET')
    ).toUpperCase()

    if (path === '/api/v1/me/onboarding') {
      if (method === 'PUT' && typeof init?.body === 'string')
        me = { ...me, ...(JSON.parse(init.body) as Partial<MeOnboarding>) }
      return json(me)
    }
    if (path === '/api/v1/auth/cli-pairing' && method === 'POST') {
      pairedAt = Date.now()
      return json({
        code: 'ABCD-EF23',
        server_url: 'https://panel.example.com',
        expires_at: new Date(pairedAt + PAIRING_MS).toISOString(),
      })
    }
    if (path === '/api/v1/auth/my-credentials')
      return json({
        sessions: [],
        tokens:
          pairedAt !== undefined && Date.now() - pairedAt > PAIRED_AFTER_MS
            ? [cliToken(pairedAt)]
            : [],
      })
    const sent =
      typeof init?.body === 'string'
        ? (JSON.parse(init.body) as Record<string, unknown>)
        : {}
    const stored = saved(method, url, sent)
    if (stored) return stored
    if (method === 'GET' && path in READS) return json(READS[path])
    if (path === '/api/v1/brand') {
      // The local brand has no mark; a real server sends the same tiers as the favicon.
      const mark = await base('/favicon.svg')
      return json({ ...BRAND, LogoSVG: await mark.text() })
    }
    if (path === '/api/v1/auth/setup-status')
      return json({ needs_setup: scene.step === 'account' })
    if (path === '/api/v1/users' && scene.member)
      return json({ error: 'forbidden' }, 403)
    if (path === '/api/v1/system/server-address')
      return json({
        source: 'detected',
        detected: { ipv4: '203.0.113.10' },
        override: {},
        ipv4: '203.0.113.10',
        public_host: 'panel.example.com',
        behind_nat: false,
        tls_terminated_upstream: false,
      })
    const dns = /^\/api\/v1\/domains\/([^/]+)\/dns-check$/.exec(path)
    if (dns)
      return json({
        domain: decodeURIComponent(dns[1] ?? ''),
        resolved: false,
        status: 'not_resolving',
      })
    if (path === '/api/v1/system/mode-suggestion')
      return json({ mode: 'server', reason_code: '', reason: '' })
    if (path === '/api/v1/git-sources/preview') return json(REPO_PREVIEW)
    if (path === '/api/v1/imports/analyze') return json(ANALYSIS)
    if (path === '/api/v1/apps' && method === 'GET') return json(apps())
    if (path === '/api/v1/apps' && method === 'POST') {
      const body = JSON.parse(
        typeof init?.body === 'string' ? init.body : '{}',
      ) as { name?: string }
      const name = body.name ?? 'storefront'
      started.set(name, Date.now())
      return json({ ...template, name }, 201)
    }
    const one = /^\/api\/v1\/service-templates\/([^/]+)(\/deploy)?$/.exec(path)
    if (one) {
      const id = decodeURIComponent(one[1] ?? SAMPLE_TEMPLATE_ID)
      if (!one[2]) return json({ id, name: id, requires_configuration: false })
      started.set(id, Date.now())
      return json({ app_id: id, services: [{ ...template, name: id }] })
    }
    const urls = /^\/api\/v1\/apps\/([^/]+)\/urls$/.exec(path)
    if (urls)
      return json({
        app: decodeURIComponent(urls[1] ?? ''),
        container_port: 80,
        bind_address: 'public',
        running: true,
        local_node: true,
        addresses: [
          {
            kind: 'public',
            url: 'http://203.0.113.10:8096',
            host: '203.0.113.10',
            port: 8096,
            reachable_hint: 'reachable',
          },
        ],
      })
    return scenario(input, init)
  }
}

export const PREVIEW_USERNAME = DEV_USERNAME

// ref: acbb340eadf0
