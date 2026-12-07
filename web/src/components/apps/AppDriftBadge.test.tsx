import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { AppDriftBadge } from './AppDriftBadge'
import { jsonResponse, renderWithProviders } from '../stacks/stacksTestUtils'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AppDriftBadge', () => {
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
