import { describe, expect, it } from 'vitest'
import type { PipelineJob } from '../types/pipelines'
import { jobEnvironment } from './pipelineEnvironment'

const base: PipelineJob = {
  key: 'ship',
  name: 'ship',
  needs: [],
  status: 'waiting_approval',
  attempt: 0,
  steps: [],
}

describe('jobEnvironment', () => {
  it('reads the environment and held state from the gate step', () => {
    const job: PipelineJob = {
      ...base,
      steps: [
        {
          index: 0,
          name: 'Environment production',
          kind: 'environment-gate',
          status: 'waiting_approval',
          attempt: 0,
        },
      ],
    }
    expect(jobEnvironment(job)).toEqual({ name: 'production', held: true })
    job.steps[0]!.status = 'succeeded'
    expect(jobEnvironment(job)?.held).toBe(false)
  })

  it('is null for a job without an environment', () => {
    expect(jobEnvironment(base)).toBeNull()
  })
})
