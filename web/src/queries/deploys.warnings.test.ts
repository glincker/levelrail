import { describe, expect, it } from 'vitest'
import { deployWarnings } from './deploys'
import type { TriggerDeployResult } from './deploys'

describe('deployWarnings', () => {
  it('lists the image and CDN warnings the server sent', () => {
    const result = {
      warning: 'not verified',
      cdn_warning: 'purge failed',
    } as TriggerDeployResult
    expect(deployWarnings(result)).toEqual([
      ['imageUnverified', 'not verified'],
      ['cdnNotPurged', 'purge failed'],
    ])
    expect(deployWarnings({} as TriggerDeployResult)).toEqual([])
  })
})
