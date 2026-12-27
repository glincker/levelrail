import { describe, expect, it } from 'vitest'
import type { TFunction } from 'i18next'
import type { DeviceAuthRequest } from '../queries/deviceAuth'
import type { NodeResource } from '../types/nodeDetail'
import type { AttentionItem } from './attention'
import { buildWaitingItems, rankAttentionItems } from './attentionWaiting'
import type { AttentionFeedItem } from '../queries/attentionFeed'
import { formatCountdown, liveDeviceRequests } from './deviceLogin'
import { buildNotifications } from '../components/shell/notifications'

const t = ((key: string) => key) as unknown as TFunction<'attention'>
const NOW = Date.parse('2026-10-09T12:00:00Z')

function login(code: string, offsetMs: number): DeviceAuthRequest {
  return {
    user_code: code,
    client_name: 'laptop',
    created_at: new Date(NOW - 1000).toISOString(),
    expires_at: new Date(NOW + offsetMs).toISOString(),
    requester_ip: '203.0.113.9',
    user_agent: 'levelrail-cli',
    ip_mismatch: false,
  }
}

describe('buildWaitingItems', () => {
  it('is empty when nothing waits', () => {
    expect(buildWaitingItems({ now: NOW, t })).toEqual([])
  })

  it('skips expired logins and keeps live ones', () => {
    const items = buildWaitingItems({
      now: NOW,
      t,
      deviceLogins: [login('LIVE-0001', 60_000), login('GONE-0002', -1)],
    })
    expect(items.map((i) => i.id)).toEqual(['device:LIVE-0001'])
  })

  it('flags stalled renewals and never-connected nodes', () => {
    const items = buildWaitingItems({
      now: NOW,
      t,
      certs: [
        {
          domain: 'a.example',
          status: 'healthy',
          renewal: 'stalled',
          expiry_class: 'incident',
          not_before: '',
          not_after: '2026-11-01T00:00:00Z',
          source: 'acme',
        },
      ],
      nodes: [
        {
          id: 'n1',
          name: 'edge',
          status_reason: 'enrolled_never_connected',
        } as NodeResource,
      ],
    })
    expect(items.map((i) => i.id)).toEqual([
      'cert-renewal:a.example',
      'node-enroll:n1',
    ])
  })
})

function guardFeed(
  subject: string,
  severity: string,
  params: Record<string, string>,
): AttentionFeedItem {
  return {
    id: `docker_guard:${subject}`,
    severity,
    kind: 'docker_guard',
    subject,
    detail: 'server english',
    title: 'server title',
    action: '',
    link: '/settings/security',
    params,
  } as AttentionFeedItem
}

describe('docker guard feed item', () => {
  it('renders each shape from params, not the server string', () => {
    const titles = [
      guardFeed('would-deny:high', 'warning', {
        more: '2',
        mode: 'audit',
        would_deny: '3',
        risk: 'high',
        top_rule: 'privileged',
      }),
      guardFeed('would-deny:low', 'warning', {
        mode: 'audit',
        would_deny: '2',
        top_rule: 'bind_undeclared',
      }),
      guardFeed('ready', 'info', { mode: 'audit', would_deny: '0' }),
      guardFeed('denied', 'warning', { mode: 'enforce', denied: '4' }),
    ]
    const out = buildWaitingItems({ now: NOW, t, feed: titles })
    expect(out.map((i) => i.title)).toEqual([
      'items.dockerGuardHighTitle',
      'items.dockerGuardWouldDenyTitle',
      'items.dockerGuardReadyTitle',
      'items.dockerGuardDeniedTitle',
    ])
    expect(out[0]?.detail).toContain('items.dockerGuardMore')
    expect(out[2]?.severity).toBe('info')
  })
})

describe('pipeline approval feed item', () => {
  it('uses its own copy and links to the run', () => {
    const [item] = buildWaitingItems({
      now: NOW,
      t,
      feed: [
        {
          id: 'pipeline_approval:r1',
          kind: 'pipeline_approval',
          severity: 'warning',
          subject: 'r1',
          detail: 'server line',
          link: '/apps/web/pipelines/runs/r1',
          title: '',
          action: '',
          params: { name: 'web', pipeline: 'release', number: '4' },
        },
      ],
    })
    expect(item?.title).toBe('items.pipelineApprovalTitle')
    expect(item?.detail).toBe('items.pipelineApprovalDetail')
    expect(item?.target).toEqual({
      kind: 'path',
      to: '/apps/web/pipelines/runs/r1',
    })
  })
})

describe('rankAttentionItems', () => {
  const item = (
    id: string,
    severity: AttentionItem['severity'],
  ): AttentionItem => ({
    id,
    severity,
    title: id,
    detail: '',
    target: { kind: 'system' },
  })

  it('puts critical first, then items waiting on a person', () => {
    const ranked = rankAttentionItems([
      item('update', 'warning'),
      item('device:A', 'warning'),
      item('app:web', 'critical'),
      item('approval:1', 'warning'),
    ])
    expect(ranked.map((i) => i.id)).toEqual([
      'app:web',
      'device:A',
      'approval:1',
      'update',
    ])
  })
})

describe('device login helpers', () => {
  it('formats countdowns and clamps at zero', () => {
    expect(formatCountdown(125_000)).toBe('2:05')
    expect(formatCountdown(-5)).toBe('0:00')
  })

  it('orders live requests by soonest expiry', () => {
    const live = liveDeviceRequests(
      [login('B', 120_000), login('A', 30_000), login('C', -10)],
      NOW,
    )
    expect(live.map((r) => r.user_code)).toEqual(['A', 'B'])
  })
})

describe('bell notifications from attention', () => {
  it('lists a pending login under approvals and avoids duplicates', () => {
    const attention = buildWaitingItems({
      now: NOW,
      t,
      deviceLogins: [login('ABCD-1234', 60_000)],
    })
    const list = buildNotifications({
      attention: [
        ...attention,
        {
          id: 'deploy:web',
          severity: 'critical',
          title: 'x',
          detail: '',
          target: { kind: 'system' },
        },
      ],
    })
    expect(list).toHaveLength(1)
    expect(list[0]).toMatchObject({
      group: 'approvals',
      href: '/settings/cli-access?user_code=ABCD-1234',
    })
  })

  it('is empty when nothing needs attention', () => {
    expect(buildNotifications({ attention: [] })).toEqual([])
  })
})

describe('host protection feed items', () => {
  function feedOf(kind: string, params: Record<string, string>) {
    return {
      id: `${kind}:x`,
      severity: 'warning',
      kind,
      subject: 'x',
      detail: 'server english',
      title: 'server title',
      action: '',
      link: '/status',
      params,
    } as AttentionFeedItem
  }

  it('maps pressure, interrupted deploy and unclean restart to keys and keeps the kind', () => {
    const items = buildWaitingItems({
      now: NOW,
      t,
      feed: [
        feedOf('host_pressure', { state: 'critical' }),
        feedOf('deploy_interrupted', { app: 'web' }),
        feedOf('unclean_restart', { count: '2', oom_likely: 'true' }),
      ],
    })
    expect(items.map((i) => i.title)).toEqual([
      'items.hostPressureCriticalTitle',
      'items.interruptedTitle',
      'items.uncleanRestartTitle',
    ])
    expect(items.map((i) => i.kind)).toEqual([
      'host_pressure',
      'deploy_interrupted',
      'unclean_restart',
    ])
  })
})

describe('token attention rows', () => {
  const tk = (
    kind: string,
    params: Record<string, string>,
  ): AttentionFeedItem => ({
    id: `${kind}:tokens`,
    severity: 'warning',
    kind,
    subject: 'tokens',
    title: 'server title',
    detail: 'server detail',
    action: '',
    link: '/settings/tokens',
    params,
  })
  const first = (f: AttentionFeedItem) =>
    buildWaitingItems({ now: NOW, t, feed: [f] })[0]

  it('labels a grouped row from count and names, not name and at', () => {
    const it = first(tk('token_expiring', { count: '3', names: 'a,b,c' }))
    expect(it?.title).toBe('items.tokensExpiringTitle')
    expect(it?.detail).toBe('items.tokenGroupExpiringDetail')
  })

  it('uses the single-token title when the group has one name', () => {
    const it = first(tk('token_expired_in_use', { count: '1', names: 'ci' }))
    expect(it?.title).toBe('items.tokenExpiredInUseTitle')
  })

  it('keeps the dated copy for the older per-token shape', () => {
    const it = first(
      tk('token_expired', { name: 'ci', at: '2026-10-01T00:00:00Z' }),
    )
    expect(it?.title).toBe('items.tokenExpiredTitle')
    expect(it?.detail).toBe('items.tokenExpiredDetail')
  })

  it('handles the git credential kinds', () => {
    expect(first(tk('git_connection_reauth', { name: 'gh' }))?.title).toBe(
      'items.gitReauthTitle',
    )
    expect(first(tk('git_token_expiring', { name: 'gh' }))?.detail).toBe(
      'server detail',
    )
  })

  it('handles the token grace sweep kind', () => {
    expect(first(tk('token_grace_sweep_failing', {}))?.title).toBe(
      'items.tokenGraceSweepTitle',
    )
  })
})

it('tells apart why scheduled SQL needs attention', () => {
  const sql = (kind: string, params: Record<string, string>) => ({
    ...guardFeed('main', 'warning', { database: 'main', name: 'a', ...params }),
    kind,
  })
  const items = buildWaitingItems({
    now: NOW,
    t,
    feed: [
      sql('sql_schedule_paused', { reason: 'unsure' }),
      sql('sql_schedule_paused', { reason: 'access' }),
      sql('sql_schedule_failing', { failures: '3' }),
    ],
  })
  expect(items.map((i) => i.detail)).toEqual([
    'items.sqlPausedUnsure',
    'items.sqlPausedAccess',
    'items.sqlFailingDetail',
  ])
})

it('says why a password rotation waits', () => {
  const [item] = buildWaitingItems({
    now: NOW,
    t,
    feed: [
      {
        ...guardFeed('main', 'warning', { reason: 'copies' }),
        kind: 'db_password_rotation',
      },
    ],
  })
  expect(item?.title).toBe('items.dbRotationTitle')
  expect(item?.detail).toBe('items.dbRotation.copies')
})

it('names the rule that removed old backups', () => {
  const [item] = buildWaitingItems({
    now: NOW,
    t,
    feed: [
      {
        ...guardFeed('web/data', 'info', {
          count: '40',
          daily: '7',
          keep: '5',
        }),
        kind: 'backup_retention_removed',
      },
    ],
  })
  expect(item?.title).toBe('items.retentionRemovedTitle')
  expect(item?.detail).toBe('items.retentionTiers items.retentionKeep')
})
