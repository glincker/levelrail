import { describe, expect, it } from 'vitest'
import { actionKey, detailRows } from './activityModel'

describe('detailRows', () => {
  it('flattens one level of nested objects into key rows', () => {
    expect(
      detailRows({
        note: 'x',
        fields: { name: 'a', ttl: 300 },
        counts: { created: 2 },
        before: { a: 1 },
      }),
    ).toEqual([
      ['note', 'x'],
      ['fields.name', 'a'],
      ['fields.ttl', '300'],
      ['counts.created', '2'],
    ])
  })

  it('keeps arrays and empty objects as one row', () => {
    expect(detailRows({ list: [1, 2], empty: {} })).toEqual([
      ['list', '[1,2]'],
      ['empty', '{}'],
    ])
  })
})

describe('actionKey', () => {
  it('labels the grant audit actions', () => {
    expect(actionKey('cloudflare.grant.create')).toBe('grant_create')
    expect(actionKey('cloudflare.grant.update')).toBe('grant_update')
    expect(actionKey('cloudflare.grant.delete')).toBe('grant_delete')
  })
})
