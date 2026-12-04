import { describe, expect, it } from 'vitest'
import { ApiError } from './apiError'
import { sourcesIncomplete } from './attentionIncomplete'

describe('sourcesIncomplete', () => {
  it('flags real failures only', () => {
    expect(sourcesIncomplete([null, new ApiError(403, 'no')])).toBe(false)
    expect(sourcesIncomplete([new ApiError(500, 'boom')])).toBe(true)
    expect(sourcesIncomplete([new Error('offline')])).toBe(true)
  })
})
