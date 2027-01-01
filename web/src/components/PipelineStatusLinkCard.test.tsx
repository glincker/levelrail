import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse } from '@/test/newAppFixtures'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { PipelineStatusLinkCard } from './PipelineStatusLinkCard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('../lib/serverAddress', () => ({
  serverUrl: (_base: string, path: string) => path,
  useServerBase: () => ({ base: '' }),
}))

afterEach(() => vi.unstubAllGlobals())

describe('PipelineStatusLinkCard', () => {
  it('asks before revoking and sends nothing until confirmed', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(jsonResponse({ revoked: 2 })))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<PipelineStatusLinkCard app="web" runId="run_1" />)
    await userEvent.click(
      screen.getByRole('button', { name: 'Revoke all links' }),
    )
    const dialog = screen.getByRole('dialog')
    expect(fetchMock).not.toHaveBeenCalled()
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Revoke all links' }),
    )
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1))
    expect(fetchMock.mock.calls[0]?.[1]?.method).toBe('DELETE')
  })
})
