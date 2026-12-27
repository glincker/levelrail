import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { CancelWindowButton } from './CancelWindowButton'

describe('CancelWindowButton', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('deletes the window only after confirming', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(null, { status: 204 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<CancelWindowButton id="m1" title="Upgrade" />)

    fireEvent.click(screen.getByRole('button', { name: 'Cancel window' }))
    await screen.findByText('Cancel Upgrade?')
    expect(fetchMock).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: 'Cancel window' }))
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1))
  })
})
