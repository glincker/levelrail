import { describe, expect, it } from 'vitest'
import type { AppListEntry } from '../types/appDetail'
import type { NodeResource } from '../types/nodeDetail'
import {
  buildAttentionItems,
  coverDisk,
  dropCovered,
  doctorSilenceKeys,
  silencedWithLegacy,
} from './attention'
import type { FailedDeploy } from '../queries/failedDeploys'
import type { AttentionFeedItem } from '../queries/attentionFeed'
import { summarizeAttention } from './attentionSummary'

const app = (name: string, variant: 'success' | 'destructive' | 'muted') =>
  ({ name, status: { label: 'x', variant } }) as unknown as AppListEntry
const node = (id: string, status: NodeResource['status']) =>
  ({ id, name: id, status }) as unknown as NodeResource

describe('buildAttentionItems', () => {
  it('returns nothing when everything is healthy', () => {
    expect(
      buildAttentionItems({
        apps: [app('a', 'success'), app('b', 'muted')],
        nodes: [node('n1', 'online'), node('n2', 'cordoned')],
        certs: [
          {
            domain: 'x.io',
            status: 'healthy',
            not_before: '',
            not_after: '',
            source: 'acme',
          },
        ],
        doctor: {
          ok: true,
          checks: [{ code: 'c', name: 'c', status: 'ok', message: '' }],
        },
      }),
    ).toEqual([])
  })

  it('flags failing apps, offline nodes, bad certs and doctor problems, critical first', () => {
    const items = buildAttentionItems({
      apps: [app('web', 'destructive')],
      nodes: [node('n1', 'offline')],
      certs: [
        {
          domain: 'a.io',
          status: 'expiring_soon',
          not_before: '',
          not_after: '2026-10-01',
          source: 'acme',
          expiry_class: 'incident',
        },
        {
          domain: 'b.io',
          status: 'expired',
          not_before: '',
          not_after: '2026-09-01',
          source: 'acme',
          expiry_class: 'incident',
        },
      ],
      doctor: {
        ok: false,
        checks: [
          { code: 'disk', name: 'Disk', status: 'warn', message: 'low' },
          { code: 'docker', name: 'Docker', status: 'fail', message: 'down' },
          { code: 'net', name: 'Net', status: 'unknown', message: '' },
        ],
      },
    })
    expect(items.map((i) => i.id)).toEqual([
      'app:web',
      'node:n1',
      'cert:b.io',
      'doctor:Docker',
      'cert:a.io',
      'doctor:Disk',
    ])
    expect(items.filter((i) => i.severity === 'critical')).toHaveLength(4)
  })

  it('ignores certificates the server did not class as incidents', () => {
    const items = buildAttentionItems({
      certs: [
        {
          domain: 'internal.example',
          status: 'expired',
          not_before: '',
          not_after: '2026-09-01',
          source: 'acme',
        },
      ],
      doctor: {
        ok: true,
        checks: [
          {
            code: 'control_plane_dr',
            name: 'Control plane disaster recovery',
            status: 'warn',
            message: 'off-box encrypted backups are not enabled',
            class: 'recommendation',
          },
        ],
      },
    })
    // The Doctor page and the server silence count key on the check name.
    expect(items.map((i) => i.id)).toEqual([
      'doctor:Control plane disaster recovery',
    ])
    expect(items[0]?.class).toBe('recommendation')
  })

  it('flags disk pressure', () => {
    const items = buildAttentionItems({
      disk: {
        level: 'critical',
        freePercent: 3,
        freeBytes: 3e9,
        reclaimableBytes: 1e9,
      },
    })
    expect(items).toHaveLength(1)
    expect(items[0]).toMatchObject({ id: 'disk', severity: 'critical' })
  })

  it.each([
    {
      name: 'with a rollback target',
      last_good_image: 'web:1',
      error: 'build failed',
      wantDetail: 'build failed',
      wantLastGood: 'web:1',
    },
    {
      name: 'without a rollback target or error',
      last_good_image: undefined,
      error: undefined,
      wantDetail: 'No error recorded',
      wantLastGood: undefined,
    },
  ])('flags a failed deploy $name', (c) => {
    const items = buildAttentionItems({
      failedDeploys: [
        {
          id: 'dep_2',
          service_name: 'web',
          image: 'web:2',
          status: 'failed',
          started_at: new Date().toISOString(),
          error: c.error,
          last_good_image: c.last_good_image,
        },
      ],
    })
    expect(items).toHaveLength(1)
    expect(items[0]).toMatchObject({
      id: 'deploy:web',
      severity: 'critical',
      target: {
        kind: 'deploy',
        app: 'web',
        image: 'web:2',
        lastGoodImage: c.wantLastGood,
      },
    })
    expect(items[0]?.detail).toContain(c.wantDetail)
  })
})

describe('doctor silence keys', () => {
  const item = { id: 'doctor:Alpha', legacyIds: ['doctor:a_code'] }

  it('returns the name key first, then the legacy code key', () => {
    expect(doctorSilenceKeys({ name: 'Alpha', code: 'a_code' })).toEqual([
      'doctor:Alpha',
      'doctor:a_code',
    ])
  })

  it('treats a legacy-only silence as silenced, and the header count agrees', () => {
    const only = (key: string) => (id: string) => id === key
    const legacy = summarizeAttention(
      [
        {
          ...item,
          severity: 'warning',
          title: 'A',
          detail: '',
          target: { kind: 'system' },
        },
      ],
      silencedWithLegacy([item], only('doctor:a_code')),
    )
    expect(legacy.count).toBe(0)
    const current = silencedWithLegacy([item], only('doctor:Alpha'))
    expect(current('doctor:Alpha')).toBe(true)
    expect(
      silencedWithLegacy([item], only('doctor:other'))('doctor:Alpha'),
    ).toBe(false)
  })
})

describe('one failure, one item', () => {
  const failing = (reason: string) =>
    ({
      name: 'web',
      status: { label: 'x', variant: 'destructive', reason },
    }) as unknown as AppListEntry
  const failed = [
    {
      service_name: 'web',
      image: 'web:1',
      reason: 'ExitedDuringReadiness',
      started_at: '2026-12-01T00:00:00Z',
    },
  ] as unknown as FailedDeploy[]
  const none = () => false
  const ids = (reason: string, isSnoozed: (id: string) => boolean = none) =>
    dropCovered(
      buildAttentionItems({
        apps: [failing(reason)],
        failedDeploys: failed,
      }),
      isSnoozed,
    ).map((i) => i.id)

  it('keeps the deploy item for the same attempt', () => {
    expect(ids('ExitedDuringReadiness')).toEqual(['deploy:web'])
  })

  it('keeps an unrelated condition', () => {
    expect(ids('CrashLoopBackOff')).toEqual(['app:web', 'deploy:web'])
  })

  it('shows the app again when the deploy item is muted', () => {
    expect(ids('ExitedDuringReadiness', (id) => id === 'deploy:web')).toEqual([
      'app:web',
      'deploy:web',
    ])
  })

  it('drops the disk item only for the local node', () => {
    const disk = {
      id: 'disk',
      severity: 'critical' as const,
      title: 'Disk almost full',
      detail: '',
      target: { kind: 'system' as const },
    }
    const node = (subject: string) => ({
      id: `node_capacity:${subject}`,
      kind: 'node_capacity',
      subject,
      severity: 'critical',
      params: { cause: 'disk' },
    })
    const covered = (subject: string) =>
      coverDisk([disk], [node(subject) as unknown as AttentionFeedItem])[0]
        ?.coveredBy
    expect(covered('local')).toBe('node_capacity:local')
    expect(covered('worker')).toBeUndefined()
  })
})
