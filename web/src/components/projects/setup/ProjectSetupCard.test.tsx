import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ProjectSetupCard } from './ProjectSetupCard'
import { renderSetup, setupServer, type SetupCall } from './testHarness'

vi.mock('@tanstack/react-router', () => ({
  useBlocker: () => ({ status: 'idle' }),
}))

describe('ProjectSetupCard', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('shows findings and repairs a failed webhook once', async () => {
    const calls: SetupCall[] = []
    vi.stubGlobal('fetch', vi.fn(setupServer(calls)))
    renderSetup(<ProjectSetupCard projectId="to" />)

    await screen.findByText(/git webhook of web failed/)
    expect(screen.getByText('No default environment')).toBeTruthy()
    expect(calls.every((c) => c.method === 'GET')).toBe(true)
    // The harness serves no retention or policy routes.
    expect(screen.getByText(/Not everything could be checked/)).toBeTruthy()
    expect(screen.queryByText('Nothing missing or different.')).toBeNull()

    await userEvent.click(
      screen.getByRole('button', { name: 'Repair webhooks (1)' }),
    )
    await screen.findByText('Repaired')
    await waitFor(() => {
      expect(screen.queryByText(/git webhook of web failed/)).toBeNull()
    })
    expect(calls.filter((c) => c.method === 'POST')).toHaveLength(1)
  })
})
