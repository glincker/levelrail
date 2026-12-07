import { describe, expect, it } from 'vitest'
import { importPlanCommand, safeOrigin } from './migrateSources'

describe('importPlanCommand', () => {
  it('names the source and strips anything secret from the URL', () => {
    const cmd = importPlanCommand(
      'cli',
      'coolify',
      'https://admin:s3cret@old.example.com/x?token=abc',
    )
    expect(cmd).toBe(
      'cli import apps --from coolify --url https://old.example.com --plan',
    )
  })

  it('maps ssh to docker-ssh and never carries a token flag', () => {
    expect(importPlanCommand('cli', 'ssh')).toContain('--from docker-ssh')
    for (const s of ['coolify', 'dokploy', 'caprover'] as const) {
      expect(importPlanCommand('cli', s)).not.toContain('--token')
    }
  })

  it('ignores a file URL', () => {
    expect(safeOrigin('file://compose')).toBeNull()
  })
})
