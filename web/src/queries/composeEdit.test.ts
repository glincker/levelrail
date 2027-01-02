import { describe, expect, it } from 'vitest'
import { composeEditUrl } from './composeEdit'

describe('composeEditUrl', () => {
  it('names the base revision and keeps profiles', () => {
    expect(
      composeEditUrl('my app', {
        compose: '',
        baseRevision: 3,
        profiles: ['a', 'b'],
      }),
    ).toBe('/api/v1/apps/my%20app/compose?base_revision=3&profiles=a%2Cb')
  })

  it('carries a policy override', () => {
    expect(
      composeEditUrl('app', {
        compose: '',
        baseRevision: 3,
        override: { reason: 'hot fix', codes: ['web:policy_x', 'policy_y'] },
      }),
    ).toBe(
      '/api/v1/apps/app/compose?base_revision=3&override_policy=true&override_policy_reason=hot+fix&override_policy_codes=web%3Apolicy_x%2Cpolicy_y',
    )
  })
})
