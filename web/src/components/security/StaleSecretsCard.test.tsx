import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { StaleSecretsCard } from './StaleSecretsCard'

vi.mock('../../hooks/useIsRoot', () => ({
  useRootAnswer: () => ({ root: true }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

it('offers a retry when old secrets cannot load', async () => {
  const fetchMock = vi.fn(() =>
    Promise.resolve(new Response('{}', { status: 500 })),
  )
  vi.stubGlobal('fetch', fetchMock)
  renderWithQueryI18n(<StaleSecretsCard />)
  await userEvent.click(await screen.findByRole('button', { name: 'Retry' }))
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })
})
