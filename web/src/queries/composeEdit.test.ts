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
})
