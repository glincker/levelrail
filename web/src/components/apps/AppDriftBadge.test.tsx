import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { AppDriftBadge } from './AppDriftBadge'
import { jsonResponse, renderWithProviders } from '../stacks/stacksTestUtils'

const canDeploy = vi.fn(() => true)
vi.mock('../../hooks/useCanDeploy', () => ({
  useCanDeploy: () => canDeploy(),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => (
    <a href="#deploys">{children}</a>
  ),
}))

afterEach(() => {
  vi.unstubAllGlobals()
  canDeploy.mockReturnValue(true)
})

function stubDrift() {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        jsonResponse({
          drifted: true,
          changes: [{ field: 'replicas', from: '1', to: '3' }],
          env_changes: [{ key: 'API_URL', status: 'changed' }],
        }),
      ),
    ),
  )
}

describe('AppDriftBadge', () => {
  it('lists the fields and env keys and links to deploys', async () => {
    stubDrift()
    renderWithProviders(<AppDriftBadge appName="web" />)
    fireEvent.click(await screen.findByRole('button'))
    expect(await screen.findByText('replicas')).toBeTruthy()
    expect(screen.getByText('3')).toBeTruthy()
    expect(screen.getByText('API_URL')).toBeTruthy()
    expect(screen.getByText('deploy')).toBeTruthy()
  })

  it('hides the deploy link without the deploy ability', async () => {
    canDeploy.mockReturnValue(false)
    stubDrift()
    renderWithProviders(<AppDriftBadge appName="web" />)
    fireEvent.click(await screen.findByRole('button'))
    expect(await screen.findByText('replicas')).toBeTruthy()
    expect(screen.queryByText('deploy')).toBeNull()
  })

  it('fetches only after the check button is clicked', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        jsonResponse({
          drifted: true,
          changes: [{ field: 'image', from: 'a', to: 'b' }],
          env_changes: [],
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithProviders(<AppDriftBadge appName="web" />)
    expect(fetchMock).not.toHaveBeenCalled()
    fireEvent.click(await screen.findByRole('button'))
    await waitFor(() => {
      expect(screen.getByText(/drift\.badge|drifted/i)).toBeTruthy()
    })
  })
})
