import { fireEvent, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { RestartInstanceButton } from './RestartInstanceButton'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

const canDeploy = vi.fn(() => true)
vi.mock('../hooks/useCanDeploy', () => ({ useCanDeploy: () => canDeploy() }))

const button = (
  <RestartInstanceButton
    appName="web"
    containerId="abc"
    containerName="web-1"
  />
)

function confirmRestart() {
  fireEvent.click(screen.getByRole('button', { name: 'Restart web-1' }))
  fireEvent.click(screen.getByRole('button', { name: 'Restart' }))
}

describe('RestartInstanceButton', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    canDeploy.mockReturnValue(true)
  })

  it('asks first, then reports success', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(Response.json({ id: 'abc', name: 'web-1' })),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(button)
    fireEvent.click(screen.getByRole('button', { name: 'Restart web-1' }))
    expect(fetchMock).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Restart' }))
    expect(await screen.findByText('Restarted web-1')).toBeTruthy()
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/apps/web/containers/abc/restart',
      expect.objectContaining({ method: 'POST' }),
    )
  })

  it('shows the server error', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json({ error: 'app is stopped' }, { status: 409 }),
        ),
      ),
    )
    renderWithQueryI18n(button)
    confirmRestart()
    expect((await screen.findByRole('alert')).textContent).toContain(
      'app is stopped',
    )
  })

  it('is hidden without the deploy ability', () => {
    canDeploy.mockReturnValue(false)
    renderWithQueryI18n(button)
    expect(screen.queryByRole('button')).toBeNull()
  })
})
