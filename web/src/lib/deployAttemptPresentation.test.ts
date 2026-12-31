import { describe, expect, it } from 'vitest'
import {
  DEPLOY_ATTEMPT_STATUS_ICON,
  DEPLOY_ATTEMPT_STATUS_TONE,
} from './deployAttemptPresentation'

describe('deploy attempt status presentation', () => {
  it('covers queued and canceled with a tone and icon', () => {
    for (const status of ['queued', 'canceled'] as const) {
      expect(DEPLOY_ATTEMPT_STATUS_TONE[status]).toBe('neutral')
      expect(DEPLOY_ATTEMPT_STATUS_ICON[status]).toBeDefined()
    }
  })

  it('keeps every status on the same key set across both maps', () => {
    const keys = Object.keys(DEPLOY_ATTEMPT_STATUS_TONE).sort()
    expect(Object.keys(DEPLOY_ATTEMPT_STATUS_ICON).sort()).toEqual(keys)
  })
})
