import { describe, expect, it } from 'vitest'
import { queueRef } from './queueRef'

describe('queueRef', () => {
  it.each([
    ['bull', 'queue:cache/emails'],
    ['jobs', 'queue:cache/jobs:emails'],
  ])('builds the reference for prefix %s', (prefix, ref) => {
    expect(queueRef('cache', prefix, 'emails')).toBe(ref)
  })
})
