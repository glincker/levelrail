import { describe, expect, it } from 'vitest'
import { DEFAULT_JOB_VALUES, toRequest } from './jobForm'

describe('job chain request', () => {
  it('sends the upstream job and no schedule', () => {
    const req = toRequest({ ...DEFAULT_JOB_VALUES, afterJob: 'st_1' })
    expect(req.after_job).toBe('st_1')
    expect(req.schedule).toBe('')
  })

  it('keeps the schedule for an unchained job', () => {
    const req = toRequest(DEFAULT_JOB_VALUES)
    expect(req.after_job).toBeUndefined()
    expect(req.schedule).toBe('0 3 * * *')
  })
})
