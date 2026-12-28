import { describe, expect, it, vi } from 'vitest'
import { QueryClient, type QueryKey } from '@tanstack/react-query'

vi.mock('../lib/pageBundle', () => ({ resetPageBundle: vi.fn() }))

import { alertNoiseKeys } from './alertNoise'
import { invalidateChangeTopic, type ChangeTopic } from './changeTopics'
import { deploymentKeys } from './deployments'

const cases: [ChangeTopic, QueryKey][] = [
  ['deploys', [...deploymentKeys.all, 'app-actions', 'web']],
  ['deploys', [...deploymentKeys.all, 'project-board']],
  ['inbox', alertNoiseKeys.history({} as never)],
  ['domains', ['maintenance', 'domains']],
  ['builds', ['build-runners', 'farm']],
]

describe('lists polled as a stream fallback', () => {
  it.each(cases)('a %s nudge reads %j again', (topic, key) => {
    const qc = new QueryClient()
    qc.setQueryData(key, [])
    invalidateChangeTopic(qc, topic)
    expect(qc.getQueryState(key)?.isInvalidated).toBe(true)
  })
})
