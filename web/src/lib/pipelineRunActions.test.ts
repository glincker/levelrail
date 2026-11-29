import { describe, expect, it } from 'vitest'
import {
  cancelJobState,
  rerunFailedState,
  retryJobState,
} from './pipelineRunActions'

describe('retryJobState', () => {
  it('allows a failed or cancelled job of a finished run', () => {
    expect(retryJobState({ status: 'failed' }, { status: 'failed' })).toEqual({
      enabled: true,
    })
    expect(
      retryJobState({ status: 'cancelled' }, { status: 'cancelled' }).enabled,
    ).toBe(true)
  })
  it('explains a running run', () => {
    expect(retryJobState({ status: 'running' }, { status: 'failed' })).toEqual({
      enabled: false,
      reason: 'running',
    })
  })
  it('explains held and rejected runs before anything else', () => {
    const hold = (state: 'pending' | 'rejected') => ({
      status: 'failed' as const,
      hold: { state, reason: 'x' },
    })
    expect(retryJobState(hold('pending'), { status: 'failed' }).reason).toBe(
      'held',
    )
    expect(retryJobState(hold('rejected'), { status: 'failed' }).reason).toBe(
      'rejected',
    )
  })
  it('refuses a job that did not fail', () => {
    expect(
      retryJobState({ status: 'failed' }, { status: 'succeeded' }).reason,
    ).toBe('notRetryable')
  })
})

describe('cancelJobState', () => {
  it('allows an open job of an active run', () => {
    expect(
      cancelJobState({ status: 'running' }, { status: 'running' }).enabled,
    ).toBe(true)
    expect(
      cancelJobState({ status: 'running' }, { status: 'pending' }).enabled,
    ).toBe(true)
  })
  it('refuses once the run or the job is done', () => {
    expect(
      cancelJobState({ status: 'failed' }, { status: 'running' }).reason,
    ).toBe('runFinished')
    expect(
      cancelJobState({ status: 'running' }, { status: 'succeeded' }).reason,
    ).toBe('jobFinished')
  })
})

describe('rerunFailedState', () => {
  it('needs a finished run with a job that did not succeed', () => {
    expect(
      rerunFailedState({ status: 'failed' }, [
        { status: 'succeeded' },
        { status: 'failed' },
      ]).enabled,
    ).toBe(true)
    expect(
      rerunFailedState({ status: 'succeeded' }, [{ status: 'succeeded' }])
        .reason,
    ).toBe('nothingFailed')
    expect(
      rerunFailedState({ status: 'running' }, [{ status: 'failed' }]).reason,
    ).toBe('running')
  })
})
