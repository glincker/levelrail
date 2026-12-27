import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DeployDetailI18n } from '../test/deployDetailI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { DeployAttempt } from '../types/deployAttempt'
import { DeployPinButton } from './DeployPinButton'

vi.mock('../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))

const attempt: DeployAttempt = {
  id: 'dep_1',
  service_name: 'web',
  image: 'web:1',
  status: 'succeeded',
  started_at: '2026-09-24T10:00:00Z',
}

function renderButton(a: DeployAttempt) {
  const fn = vi.fn(() =>
    Promise.resolve({
      ok: true,
      status: 200,
      json: () => Promise.resolve({}),
    } as Response),
  )
  vi.stubGlobal('fetch', fn)
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <DeployDetailI18n>
        <DeployPinButton appName="web" attempt={a} />
      </DeployDetailI18n>
    </QueryClientProvider>,
  )
  return fn
}

afterEach(() => vi.unstubAllGlobals())

describe('DeployPinButton', () => {
  it.each([
    [false, 'Keep this release', 'PUT'],
    [true, 'Stop keeping this release', 'DELETE'],
  ])('pinned=%s sends %s', async (pinned, label, method) => {
    const fn = renderButton({ ...attempt, pinned })
    fireEvent.click(screen.getByRole('button', { name: label }))
    await waitFor(() =>
      expect(fn).toHaveBeenCalledWith('/api/v1/apps/web/deploys/dep_1/pin', {
        method,
      }),
    )
  })

  it('is not offered for a failed deploy', () => {
    renderButton({ ...attempt, status: 'failed' })
    expect(screen.queryByRole('button')).toBeNull()
  })
})
