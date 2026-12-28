import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DeployDetailI18n } from '../../test/deployDetailI18n'
import type { DeployAttempt } from '../../types/deployAttempt'
import { DeployResumedNotice } from './DeployResumedNotice'

const mutate = vi.hoisted(() => vi.fn())
vi.mock('../../queries/deploys', () => ({
  useTriggerDeploy: () => ({ mutate, isPending: false }),
}))
const rebuild = vi.hoisted(() => vi.fn())
vi.mock('../../queries/rebuildApp', () => ({
  useRebuildApp: () => ({ mutate: rebuild, isPending: false }),
}))

afterEach(() => {
  cleanup()
  mutate.mockReset()
  rebuild.mockReset()
})

function show(
  reason: string | undefined,
  canRetry = true,
  commit_sha?: string,
) {
  const attempt = {
    id: 'dep_1',
    image: 'web:2',
    reason,
    commit_sha,
  } as DeployAttempt
  render(
    <DeployDetailI18n>
      <DeployResumedNotice
        appName="web"
        attempt={attempt}
        canRetry={canRetry}
      />
    </DeployDetailI18n>,
  )
}

const STOPPED =
  'interrupted: the control plane restarted while this deploy was running'

describe('DeployResumedNotice', () => {
  it('shows nothing for a deploy no restart touched', () => {
    show(undefined)
    expect(screen.queryByRole('status')).toBeNull()
  })

  it('says the rollout was resumed, with no retry', () => {
    show('recovered: the control plane restarted after this deploy cut over')
    expect(screen.getByRole('status').textContent).toContain('resumed')
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('retries a deploy that was not resumed', () => {
    show(STOPPED)
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(mutate).toHaveBeenCalledWith(
      { image: 'web:2', rerunOf: 'dep_1' },
      expect.anything(),
    )
  })

  it('builds the commit again when the deploy came from one', () => {
    show(STOPPED, true, 'abc')
    expect(screen.getByRole('status').textContent).toContain(
      'may already be applied',
    )
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(rebuild).toHaveBeenCalledWith(
      { noCache: false, commit: 'abc', rerunOf: 'dep_1' },
      expect.anything(),
    )
    expect(mutate).not.toHaveBeenCalled()
  })

  it('offers no retry once a newer deploy exists', () => {
    show(STOPPED, false)
    expect(screen.queryByRole('button')).toBeNull()
  })
})
