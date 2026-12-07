import { describe, expect, it, vi } from 'vitest'
import { QueryClient } from '@tanstack/react-query'

const resetPageBundle = vi.hoisted(() => vi.fn())
vi.mock('../lib/pageBundle', () => ({ resetPageBundle }))

import { invalidateChangeTopic } from './changeTopics'

describe('invalidateChangeTopic', () => {
  it('drops held page bundle entries when a change is reported', () => {
    invalidateChangeTopic(new QueryClient(), 'apps')
    expect(resetPageBundle).toHaveBeenCalledTimes(1)
  })
})
