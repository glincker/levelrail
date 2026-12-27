// Reads the outcome notes internal/api/git_webhook.go stores on a delivery, so the panel can explain them.
import type { WebhookDelivery } from '../types/webhookDelivery'
import { gitRepoWebUrl } from './gitRepoWebUrl'

export type DeliveryReason =
  | 'branch'
  | 'branchPattern'
  | 'tagPattern'
  | 'releaseOnly'
  | 'manualOnly'
  | 'pathFilter'
  | 'skipMarker'
  | 'otherRepo'
  | 'stale'
  | 'unsigned'
  | 'duplicate'
  | 'buildOnly'
  | 'ciGate'

export interface DeliveryOutcome {
  state: 'started' | 'queued' | 'skipped' | 'other'
  reason?: DeliveryReason
  values: Record<string, string>
}

const REASONS: [RegExp, DeliveryReason, string[]?][] = [
  [
    /push to "([^"]*)", deploys trigger on "([^"]*)" only/,
    'branch',
    ['ref', 'target'],
  ],
  [/does not match the branch pattern/, 'branchPattern'],
  [/does not match the tag pattern/, 'tagPattern'],
  [/which only deploys on a tag push/, 'releaseOnly'],
  [/which only deploys on request/, 'manualOnly'],
  [
    /^skipped: (every changed path|no changed path|no changed file)/,
    'pathFilter',
  ],
  [/head commit contains (.+?)(;|$)/, 'skipMarker', ['marker']],
  [/(?:push|release) is for (\S+), this app tracks (\S+)/, 'otherRepo'],
  [/is already (deployed|in flight)|older than|is already /, 'stale'],
  [/signed commits are required/, 'unsigned'],
  [/^(duplicate delivery|replayed body)/, 'duplicate'],
  [/^build only repository/, 'buildOnly'],
  [/^skipped by CI gate/, 'ciGate'],
]

export function deliveryOutcome(d: WebhookDelivery): DeliveryOutcome {
  const note = (d.note ?? '').trim()
  const ok = d.signature_valid && d.status_code < 400
  for (const [pattern, reason, names] of REASONS) {
    const match = pattern.exec(note)
    if (!ok || !match) continue
    const values: Record<string, string> = {}
    names?.forEach((name, i) => {
      values[name] = (match[i + 1] ?? '').replace(/^refs\/(heads|tags)\//, '')
    })
    return { state: 'skipped', reason, values }
  }
  if (!ok) return { state: 'other', values: {} }
  if (note.startsWith('deploy queued')) return { state: 'queued', values: {} }
  if (d.attempt_id) return { state: 'started', values: {} }
  if (/^(ignored|skipped)/.test(note)) return { state: 'skipped', values: {} }
  return { state: 'other', values: {} }
}

// The pushed head of a stored delivery, or null when the payload was cut or names none.
export function deliveryHeadSha(d: WebhookDelivery): string | null {
  if (d.payload_truncated) return null
  try {
    const body = JSON.parse(d.payload) as { after?: unknown } | null
    const after = body?.after
    return typeof after === 'string' && /^(?!0+$)[0-9a-f]{40,64}$/.test(after)
      ? after
      : null
  } catch {
    return null
  }
}

const HOOK_PATHS: Record<string, string> = {
  github: '/settings/hooks',
  gitea: '/settings/hooks',
  forgejo: '/settings/hooks',
  gitlab: '/-/hooks',
  bitbucket: '/admin/webhooks',
}

const HOSTS: Record<string, string> = {
  'github.com': 'github',
  'gitlab.com': 'gitlab',
  'bitbucket.org': 'bitbucket',
  'codeberg.org': 'forgejo',
}

// The provider's own page for testing and resending a webhook, or null when it cannot be known.
export function providerWebhooksUrl(
  repoUrl: string,
  provider?: string,
): string | null {
  const web = gitRepoWebUrl(repoUrl)
  if (!web) return null
  const host = new URL(web).host
  const known = HOSTS[host]
  // Bitbucket Server has its own paths, so only the cloud host gets a link.
  if (provider === 'bitbucket' && known !== 'bitbucket') return null
  const path = HOOK_PATHS[known ?? provider ?? '']
  return path ? web + path : null
}

// ref: f734b53681e3
