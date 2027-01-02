import { describe, expect, it } from 'vitest'
import { lossOptions, minutesBlock } from './lossChoice'

describe('lossChoice', () => {
  it('offers minutes only where the engine can restore to a point in time', () => {
    for (const engine of ['postgres', 'mysql', 'mariadb', 'mongodb']) {
      expect(lossOptions(engine)).toContain('minutes')
    }
    for (const engine of ['redis', 'valkey', 'clickhouse', undefined]) {
      expect(lossOptions(engine)).not.toContain('minutes')
    }
  })

  it('blocks minutes the server would refuse', () => {
    expect(minutesBlock('postgres', false, 'r2')).toBe('remoteNode')
    expect(minutesBlock('mongodb', true, 'sftp')).toBe('needsS3')
    expect(minutesBlock('mysql', false, 'sftp')).toBeNull()
  })
})
