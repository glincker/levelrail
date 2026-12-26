import { describe, expect, it } from 'vitest'
import {
  rerunRequest,
  tickedByDefault,
  type RecoveryItem,
} from '../../lib/outageRecovery'

const item: RecoveryItem = {
  kind: 'deploy',
  id: 'dep_1',
  app: 'web',
  name: 'web',
  status: 'failed',
  failed_at: '2026-05-04T09:00:00Z',
  failure: 'failed to push',
  failures: 1,
  can_rerun: true,
  side_effects: ['deploys'],
  needs_pick: false,
}

describe('deploy recovery', () => {
  it('retries the build and leaves code errors unticked', () => {
    expect(rerunRequest(item)?.path).toBe('/api/v1/apps/web/builds/dep_1/retry')
    expect(tickedByDefault(item)).toBe(true)
    expect(tickedByDefault({ ...item, needs_pick: true })).toBe(false)
  })
})
