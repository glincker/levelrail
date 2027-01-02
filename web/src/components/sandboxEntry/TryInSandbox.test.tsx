import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { TryInSandbox } from './TryInSandbox'

vi.mock('../sandbox/SandboxRunner', () => ({
  SandboxRunner: ({ defaultCommand }: { defaultCommand: string }) => (
    <form
      onSubmit={(e) => {
        e.preventDefault()
      }}
    >
      <output>{defaultCommand}</output>
      <button type="submit">run</button>
    </form>
  ),
}))

function setup(accounts: unknown[], image: string) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(new Response(JSON.stringify({ accounts }))),
  )
  vi.stubGlobal('fetch', fetchMock)
  const parentSubmit = vi.fn()
  renderWithQueryI18n(
    <form onSubmit={parentSubmit}>
      <TryInSandbox image={image} />
    </form>,
  )
  return { fetchMock, parentSubmit }
}

const account = { id: 'a1', name: 'main' }

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('TryInSandbox', () => {
  it('prefills only the image and never submits the host form', async () => {
    const user = userEvent.setup()
    const { parentSubmit } = setup([account], 'nginx:1.27')
    await user.click(
      await screen.findByRole('button', { name: /try in a sandbox/i }),
    )
    expect(
      await screen.findByText('docker run --rm nginx:1.27'),
    ).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'run' }))
    expect(parentSubmit).not.toHaveBeenCalled()
  })

  it('shows nothing without a connected account', async () => {
    const { fetchMock } = setup([], 'nginx')
    await vi.waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it.each(['', 'nginx; rm -rf /', '-v/:/host', 'user:pw@host/app'])(
    'refuses %j as an image reference',
    (image) => {
      const { fetchMock } = setup([account], image)
      expect(screen.queryByRole('button')).not.toBeInTheDocument()
      expect(fetchMock).not.toHaveBeenCalled()
    },
  )
})
