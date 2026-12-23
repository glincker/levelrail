import { describe, expect, it } from 'vitest'
import { alertCause } from './alertCause'
import type { InboxEntry } from './inboxEntries'
import type { DeployAttempt } from '../types/deployAttempt'

const WIN = 60 * 60_000
const AT = '2026-12-20T12:00:00Z'

function entry(over: Partial<InboxEntry> = {}): InboxEntry {
  return {
    id: 'a1',
    kind: 'alert',
    severity: 'critical',
    title: 't',
    detail: '',
    href: '/alerts',
    read: false,
    archived: false,
    deletable: true,
    resolved: false,
    groupKey: 'r1|web|',
    at: AT,
    ...over,
  }
}

function deploy(over: Partial<DeployAttempt> = {}): DeployAttempt {
  return {
    id: 'd1',
    service_name: 'web',
    image: 'web:1',
    commit_sha: 'abcdef1234567',
    status: 'succeeded',
    started_at: '2026-12-20T11:48:00Z',
    finished_at: '2026-12-20T11:50:00Z',
    ...over,
  }
}

describe('alertCause', () => {
  it('names a deploy that finished 10 minutes before', () => {
    expect(alertCause(entry(), [deploy()], WIN)).toEqual({
      ref: 'abcdef1',
      finishedAt: '2026-12-20T11:50:00Z',
    })
  })
  it('picks the latest eligible deploy', () => {
    const late = deploy({
      commit_sha: '9999999aaa',
      finished_at: '2026-12-20T11:55:00Z',
    })
    expect(alertCause(entry(), [deploy(), late], WIN)?.ref).toBe('9999999')
  })
  it('ignores a deploy after the alert start', () => {
    expect(
      alertCause(
        entry(),
        [deploy({ finished_at: '2026-12-20T12:05:00Z' })],
        WIN,
      ),
    ).toBeNull()
  })
  it('ignores a deploy outside the window', () => {
    expect(
      alertCause(
        entry(),
        [deploy({ finished_at: '2026-12-20T09:00:00Z' })],
        WIN,
      ),
    ).toBeNull()
  })
  it('ignores failed deploys and other apps', () => {
    expect(alertCause(entry(), [deploy({ status: 'failed' })], WIN)).toBeNull()
    expect(
      alertCause(entry(), [deploy({ service_name: 'api' })], WIN),
    ).toBeNull()
  })
  it('is null for node alerts', () => {
    expect(
      alertCause(entry({ groupKey: 'r1||node1' }), [deploy()], WIN),
    ).toBeNull()
  })
  it('is null on missing data', () => {
    expect(alertCause(entry({ at: undefined }), [deploy()], WIN)).toBeNull()
    expect(alertCause(entry(), undefined, WIN)).toBeNull()
    expect(
      alertCause(entry(), [deploy({ finished_at: undefined })], WIN),
    ).toBeNull()
  })
})
