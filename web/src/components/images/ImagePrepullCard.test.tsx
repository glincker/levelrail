import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { ImagePrepullCard } from './ImagePrepullCard'

const abilities = vi.hoisted(() => ({ root: true }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => abilities.root }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
  abilities.root = true
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

describe('ImagePrepullCard', () => {
  it('posts the prefilled image and shows success', async () => {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        url.includes('prepull')
          ? json({ node: '', ref: 'nginx:1.27', pulled: true })
          : json([]),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<ImagePrepullCard defaultRef="nginx:1.27" />)
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'Pre-pull' }))
    expect(await screen.findByRole('status')).toHaveTextContent('nginx:1.27')
  })

  it('shows the server error', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.includes('prepull')
            ? json({ error: 'pull failed' }, 502)
            : json([]),
        ),
      ),
    )
    renderWithQueryI18n(<ImagePrepullCard defaultRef="x:1" />)
    await userEvent
      .setup()
      .click(screen.getByRole('button', { name: 'Pre-pull' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })

  it('is disabled with a hint without Root', () => {
    abilities.root = false
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json([]))),
    )
    renderWithQueryI18n(<ImagePrepullCard defaultRef="x:1" />)
    expect(screen.getByRole('button', { name: 'Pre-pull' })).toBeDisabled()
    expect(screen.getByText(/Root/)).toBeInTheDocument()
  })
})
