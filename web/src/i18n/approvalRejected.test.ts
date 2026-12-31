import { describe, expect, it } from 'vitest'
import deploys from '../locales/en/deploys.json'
import risky from '../locales/en/riskyApprovals.json'

// The same reject toast serves delete and restore approvals, so it must not name a deploy.
describe('approval rejected toast', () => {
  it('does not call a delete or restore approval a deploy', () => {
    expect(deploys.approvalBanner.rejected).not.toMatch(/deploy/i)
    expect(risky.queue.rejected).not.toMatch(/deploy/i)
  })
})
