import { describe, expect, it } from 'vitest'
import type { AuditLogEntry } from '../queries/auditLog'
import { actorKind, appChanges } from './appActions'

const entry = (over: Partial<AuditLogEntry>): AuditLogEntry => ({
  id: '1',
  actor_type: 'user',
  actor_id: 'u',
  actor_name: 'sam',
  ability: 'write',
  method: 'POST',
  path: '/api/v1/apps/web/restart',
  status_code: 202,
  remote_addr: '',
  created_at: '2026-01-01T00:00:00Z',
  client_kind: 'dashboard',
  ...over,
})

describe('app actions', () => {
  it('keeps only writes on the exact app', () => {
    const list = [
      entry({}),
      entry({ id: '2', path: '/api/v1/apps/web2/restart' }),
      entry({ id: '3', method: 'GET' }),
    ]
    expect(appChanges(list, 'web').map((e) => e.id)).toEqual(['1'])
  })

  it('names an agent before its token', () => {
    expect(actorKind(entry({ actor_type: 'token', agent_name: 'bot' }))).toBe(
      'agent',
    )
    expect(actorKind(entry({ actor_type: 'token' }))).toBe('token')
  })
})
