import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderInRouter } from '../test/renderInRouter'
import { DeployAttemptsList } from './DeployAttemptsList'

vi.mock('../queries/deployAttempts', () => ({
  olderDeployAttemptsCursor: () => 'c1',
  fetchDeployAttemptsPage: () => Promise.reject(new Error('boom')),
}))
vi.mock('./DeployAttemptRow', () => ({ DeployAttemptRow: () => null }))
vi.mock('./DeployBisectPanel', () => ({ DeployBisectPanel: () => null }))
vi.mock('./deployHistory/DeployHistoryStrip', () => ({
  DeployHistoryStrip: () => null,
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DeployAttemptsList', () => {
  it('says when loading older deploys failed', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise<Response>(() => undefined)),
    )
    await renderInRouter(
      <DeployAttemptsList
        appName="web"
        attempts={[
          {
            id: 'a1',
            status: 'succeeded',
            image: 'web:1',
            started_at: '2026-12-30T00:00:00Z',
          } as never,
        ]}
      />,
    )
    await userEvent
      .setup()
      .click(await screen.findByRole('button', { name: /load older/i }))
    expect(
      await screen.findByText('Could not load older deploys'),
    ).toBeInTheDocument()
  })
})
