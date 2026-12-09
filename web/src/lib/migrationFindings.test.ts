import { describe, expect, it } from 'vitest'
import { parseMigrationRefusal } from './migrationFindings'

describe('parseMigrationRefusal', () => {
  it('reads findings from a refused deploy', () => {
    const parsed = parseMigrationRefusal(
      'the migration safety check blocked this deploy. [critical] drop_column users.name: Dropping a column loses data.\n  safer: Stop reading it first.\n[warn] index : Locks writes.\n  safer: Build it concurrently.\nmore findings not shown\n',
    )
    expect(parsed?.findings).toEqual([
      {
        severity: 'critical',
        kind: 'drop_column',
        object: 'users.name',
        message: 'Dropping a column loses data.',
        safer: 'Stop reading it first.',
      },
      {
        severity: 'warn',
        kind: 'index',
        object: '',
        message: 'Locks writes.',
        safer: 'Build it concurrently.',
      },
    ])
    expect(parsed?.summary).toBe(
      'the migration safety check blocked this deploy. more findings not shown',
    )
  })

  it('ignores other errors', () => {
    expect(parseMigrationRefusal('image not found')).toBeNull()
  })
})
