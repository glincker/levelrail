import { describe, expect, it } from 'vitest'
import { classifyFailure, identityOf } from './credentialChecks'

describe('credentialChecks', () => {
  it('classifies known failures and leaves unknown ones without a hint', () => {
    expect(
      classifyFailure({ ok: false, message: 'main account key refused' }),
    ).toBe('mainAccount')
    expect(
      classifyFailure({
        ok: false,
        message: 'x',
        needs: 'ecs:DescribeRegions',
      }),
    ).toBe('permission')
    expect(
      classifyFailure({ ok: false, message: 'Could not complete a call' }),
    ).toBe('network')
    expect(classifyFailure({ ok: false, message: 'InvalidAccessKeyId' })).toBe(
      'badKey',
    )
    expect(classifyFailure({ ok: false, message: 'weird' })).toBe('other')
  })
  it('extracts identity only from plugin detail', () => {
    expect(identityOf('Connected: RAM user app')).toBe('RAM user app')
    expect(
      identityOf(
        'Connected: the provider accepted the credential for a read-only call.',
      ),
    ).toBe('')
  })
})
