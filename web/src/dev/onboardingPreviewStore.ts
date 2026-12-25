// DEV only: remembers what the optional onboarding steps save, so each wizard can be walked to its end.
import type { OAuthProviderSettings } from '../queries/oauth'
import type { DoctorExplanation } from '../queries/doctorExplain'
import type { UpdatePreflight } from '../queries/updates'
import type { UpgradePolicy } from '../queries/upgradeSchedule'
import type { BackupTarget } from '../types/backupTarget'
import type { NotificationChannel } from '../types/notificationChannel'
import type { FieldDescriptor, FieldType } from '../types/fieldDescriptor'
import { json } from './interceptor'

type Body = Record<string, unknown>

const text = (value: unknown) => (typeof value === 'string' ? value : '')

const VERSION = '2.0.1'
const HOUR_MS = 3_600_000
// Long enough to see the invite wait before the log confirms it.
const MAIL_LOGGED_AFTER_MS = 3000

const PREFLIGHT: UpdatePreflight = {
  current_version: VERSION,
  latest_version: VERSION,
  update_available: false,
  release_url: null,
  release_notes: '',
  checks: [],
  blocked: false,
  upgrade_command: '',
  rollback_command: '',
}

// Same wording as the server's own table for the checks this preview lists.
const EXPLAIN: Record<string, readonly [string, string, string]> = {
  control_plane_backup: [
    'The control plane has no recent backup.',
    'Losing the host would lose your settings and secrets.',
    'Press Fix on this check in Doctor. It takes a backup now.',
  ],
  docker: [
    'The container engine is not answering.',
    'Nothing can build, deploy or restart until it answers.',
    'Start the engine on the host, then press Re-check on this check.',
  ],
  disk_space: [
    'The disk that holds your data is nearly full.',
    'A full disk stops deploys, builds and databases.',
    'Press Fix on this check in Doctor. It lists what can be reclaimed and asks first.',
  ],
  hardware_health: [
    'The kernel reports a hardware fault, or an early sign of one, on this host.',
    'A failing disk, array or memory stick can lose data and take every app down.',
    'Back up now, then ask your provider to check the hardware.',
  ],
}

function explain(id: string): DoctorExplanation {
  const [plain, why, next] = EXPLAIN[id] ?? [
    'This check did not pass.',
    'Something on the host may not work as expected.',
    'Open the check details, then press Re-check.',
  ]
  return { id, plain, why, next, kind: 'manual' }
}

const channelField = (
  id: string,
  key: string,
  type: FieldType,
  kinds?: string[],
  placeholder?: string,
): FieldDescriptor => ({
  id,
  key,
  type,
  label_key: `integrations:fields.notificationChannel.${id}.label`,
  help_key: `integrations:fields.notificationChannel.${id}.help`,
  required: true,
  secret: type === 'secret',
  ...(kinds ? { show_when: [{ field: 'kind', equals: kinds }] } : {}),
  ...(placeholder ? { placeholder } : {}),
  doc: '',
})

const CHANNEL_FIELDS: FieldDescriptor[] = [
  {
    ...channelField('kind', 'kind', 'select'),
    default: 'slack',
    options: ['slack', 'discord', 'teams', 'telegram', 'ntfy', 'email'],
  },
  channelField('name', 'name', 'string', undefined, 'e.g. Team Slack'),
  channelField(
    'notify_url_webhook',
    'notify_url',
    'secret',
    ['slack', 'discord', 'teams', 'telegram'],
    'https://hooks.example.com/...',
  ),
  channelField(
    'notify_url_email',
    'notify_url',
    'string',
    ['email'],
    'ops@example.com',
  ),
  channelField(
    'notify_url_ntfy',
    'notify_url',
    'secret',
    ['ntfy'],
    'https://ntfy.sh/my-topic',
  ),
]

const SECRET_KEYS = /(password|secret|secret_access_key|api_key|server_token)$/

/** Secrets are write-only on the real server: only a *_set flag comes back. */
function withoutSecrets(body: Body): Body {
  return Object.fromEntries(
    Object.entries(body).map(([key, value]) =>
      SECRET_KEYS.test(key) ? [`${key}_set`, value !== ''] : [key, value],
    ),
  )
}

const POLICY: UpgradePolicy = {
  mode: 'off',
  effective: 'off',
  window_cron: '0 3 * * *',
  window_duration_minutes: 60,
  timezone: '',
  server_timezone: 'UTC',
  min_release_age_days: 1,
  notify_channel_ids: [],
  paused: false,
  next_window: null,
}

/** createPreviewStore answers the settings routes the optional steps read and write. */
export function createPreviewStore(
  oauthProviders: OAuthProviderSettings[],
  mailReady = false,
) {
  let oauth = oauthProviders
  let email: Body = {
    backend: mailReady ? 'resend' : '',
    ses_regions: ['us-east-1'],
    ...(mailReady ? { from_address: 'noreply@example.com' } : {}),
  }
  let providers: Body[] = mailReady
    ? [
        {
          id: 'preview-mail',
          role: 'primary',
          enabled: true,
          backend: 'resend',
          resend_api_key_set: true,
        },
      ]
    : []
  let mails: { at: number; row: Body }[] = []
  let targets: BackupTarget[] = []
  let channels: NotificationChannel[] = []
  let invites: Body[] = mailReady
    ? [
        {
          id: 'preview-invite',
          email: 'sam@example.com',
          role: 'operator',
          abilities: [],
          created_at: new Date(Date.now() - 24 * HOUR_MS).toISOString(),
          expires_at: new Date(Date.now() + 48 * HOUR_MS).toISOString(),
          expired: false,
        },
      ]
    : []
  let policy = POLICY
  let updates = { channel: 'stable', auto_update_enabled: false }
  let lastCheck = new Date(Date.now() - 2 * HOUR_MS).toISOString()
  let twoFactor = false
  let made = 0
  const nextId = (kind: string) => `preview-${kind}-${++made}`

  const policyNow = (): UpgradePolicy => {
    const [minute = '0', hour = '3'] = policy.window_cron.split(' ')
    const start = new Date()
    start.setDate(start.getDate() + 1)
    start.setHours(Number(hour), Number(minute), 0, 0)
    const end = start.getTime() + policy.window_duration_minutes * 60_000
    const active = policy.mode !== 'off' && !policy.paused
    return {
      ...policy,
      effective: policy.mode,
      next_window: active
        ? {
            start: start.toISOString(),
            end: new Date(end).toISOString(),
            source: 'upgrade_policy',
            active: false,
          }
        : null,
      status: {
        state: active ? 'ready' : 'off',
        can_apply: true,
        check_failures: 0,
        last_check_at: lastCheck,
      },
    }
  }

  return function answer(
    method: string,
    url: URL,
    body: Body,
  ): Response | undefined {
    const path = url.pathname
    const none = () => new Response(null, { status: 204 })
    const write = method !== 'GET'
    if (path === '/api/v1/doctor/explain')
      return json(explain(url.searchParams.get('id') ?? ''))

    if (path === '/api/v1/settings/ingress/https' && !write)
      return json({
        state: 'issued',
        domain: 'panel.example.com',
        public_host: 'panel.example.com',
        staging: false,
        issuer: "Let's Encrypt",
        not_after: new Date(Date.now() + 60 * 86_400_000).toISOString(),
      })

    if (path === '/api/v1/settings/oauth') return json(oauth)
    const provider = /^\/api\/v1\/settings\/oauth\/([^/]+)$/.exec(path)?.[1]
    if (provider && write) {
      const { client_secret: secret, ...rest } = body
      const saved = {
        ...rest,
        provider,
        enabled: body.enabled === true,
        has_client_secret: typeof secret === 'string' && secret !== '',
      }
      oauth = oauth.map((p) => (p.provider === provider ? saved : p))
      return json(saved)
    }

    if (path === '/api/v1/settings/email') {
      if (write) email = { ...email, ...withoutSecrets(body) }
      return json(email)
    }
    if (path === '/api/v1/settings/email/status')
      return json({
        configured: providers.length > 0,
        provider: providers[0]?.backend ?? '',
        sent_24h: 0,
        failed_24h: 0,
      })
    if (/^\/api\/v1\/settings\/email\/(providers\/[^/]+\/)?test$/.test(path))
      return json({
        to: body.to,
        provider: providers[0]?.backend ?? '',
        message_id: 'preview-message',
        attempts: 1,
      })
    if (path === '/api/v1/settings/email/providers') {
      if (!write) return json({ providers })
      const saved = {
        role: 'primary',
        enabled: true,
        ...withoutSecrets(body),
        id: nextId('mail'),
      }
      providers = [...providers, saved]
      return json(saved, 201)
    }
    const mail = /^\/api\/v1\/settings\/email\/providers\/([^/]+)$/.exec(path)
    if (mail && method === 'PUT') {
      const saved = { ...withoutSecrets(body), id: mail[1] }
      providers = providers.map((p) =>
        p.id === mail[1] ? { ...p, ...saved } : p,
      )
      return json(saved)
    }

    if (path === '/api/v1/backup-targets') {
      if (!write) return json(targets)
      const target: BackupTarget = {
        id: nextId('target'),
        name: text(body.name),
        provider: (body.provider ?? 'custom') as BackupTarget['provider'],
        bucket: text(body.bucket),
        created_at: new Date().toISOString(),
        encrypt_dumps: false,
      }
      targets = [...targets, target]
      return json(target, 201)
    }
    if (/^\/api\/v1\/backup-targets\/[^/]+\/test$/.test(path)) return none()

    if (path === '/api/v1/field-descriptors/notification-channels')
      return json({ name: 'notification-channels', fields: CHANNEL_FIELDS })
    if (path === '/api/v1/notification-channels') {
      if (!write) return json(channels)
      const now = new Date().toISOString()
      const channel: NotificationChannel = {
        id: nextId('channel'),
        name: text(body.name),
        kind: (body.kind ?? 'slack') as NotificationChannel['kind'],
        notify_url: '',
        enabled: true,
        interactive_approvals: false,
        has_interactive_secret: false,
        notify_device_login: false,
        notify_device_login_expired: false,
        created_at: now,
        updated_at: now,
      }
      channels = [...channels, channel]
      return json(channel, 201)
    }
    if (/^\/api\/v1\/notification-channels\/([^/]+\/)?test$/.test(path))
      return none()

    if (path === '/api/v1/updates')
      return json({
        current_version: VERSION,
        latest_version: VERSION,
        update_available: false,
        release_url: null,
        published_at: null,
        checked_at: lastCheck,
      })
    if (path === '/api/v1/updates/auto') {
      if (write) policy = { ...policy, ...body }
      return json(policyNow())
    }
    if (path === '/api/v1/updates/settings') {
      if (write) updates = { ...updates, ...body }
      return json(updates)
    }
    if (path === '/api/v1/updates/preflight') {
      if (url.searchParams.has('refresh')) lastCheck = new Date().toISOString()
      return json(PREFLIGHT)
    }
    if (path === '/api/v1/updates/backup-now')
      return json({
        backup: {
          name: 'control-plane',
          size_bytes: 4_812_000,
          created_at: new Date().toISOString(),
        },
        preflight: PREFLIGHT,
      })

    if (path === '/api/v1/settings/email/deliveries') {
      const q = url.searchParams.get('q') ?? ''
      return json({
        deliveries: mails
          .filter((m) => m.at <= Date.now() && String(m.row.to).includes(q))
          .map((m) => m.row),
      })
    }
    const revoked = /^\/api\/v1\/invites\/([^/]+)$/.exec(path)
    if (revoked && method === 'DELETE') {
      invites = invites.filter((i) => i.id !== revoked[1])
      return none()
    }
    if (path === '/api/v1/invites') {
      if (!write) return json(invites)
      if (invites.some((i) => i.email === body.email))
        return json(
          { error: 'a pending invite already exists for this email' },
          409,
        )
      const now = Date.now()
      const invite = {
        abilities: [],
        ...body,
        id: nextId('invite'),
        created_at: new Date(now).toISOString(),
        expires_at: new Date(now + 72 * HOUR_MS).toISOString(),
        expired: false,
      }
      invites = [...invites, invite]
      if (providers.length > 0)
        mails = [
          {
            at: now + MAIL_LOGGED_AFTER_MS,
            row: {
              id: nextId('delivery'),
              created_at: invite.created_at,
              provider: providers[0]?.backend,
              to: body.email,
              kind: 'user_invite',
              status: 'sent',
              message_id: 'preview-message',
              error: '',
              error_kind: '',
              attempts: 1,
            },
          },
          ...mails,
        ]
      return json(
        {
          ...invite,
          link: `https://panel.example.com/accept-invite#token=${'preview-'.repeat(8)}${invite.id}`,
        },
        201,
      )
    }

    if (path === '/api/v1/auth/2fa')
      return json({
        enabled: twoFactor,
        recovery_codes_remaining: twoFactor ? 8 : 0,
        available: true,
      })
    if (path === '/api/v1/auth/2fa/setup')
      return json({
        secret: 'PREVIEW',
        provisioning_uri:
          'otpauth://totp/Preview:preview?secret=PREVIEW&issuer=Preview',
      })
    if (path === '/api/v1/auth/2fa/confirm') {
      twoFactor = true
      return json({
        recovery_codes: Array.from(
          { length: 8 },
          (_, i) => `preview-code-${i + 1}`,
        ),
      })
    }

    if (path === '/api/v1/migration/adopt/folders')
      return json({
        root: url.searchParams.get('path') ?? '',
        truncated: false,
        projects: [
          {
            name: 'photos',
            app_name: 'photos',
            path: '/opt/stacks/photos',
            compose_file: 'compose.yml',
            services: [{ name: 'web', image: 'nginx:1.27' }],
            volumes: [],
            env: [],
            warnings: [],
            blockers: [],
            running: true,
          },
        ],
      })
    if (path === '/api/v1/migration/adopt/folders/apply')
      return json({ app: 'photos', services: ['web'], volumes: [] })
    return undefined
  }
}

// ref: 7399509a4d1b
