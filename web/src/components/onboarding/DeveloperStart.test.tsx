import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { DeveloperStart } from './DeveloperStart'

vi.mock('@tanstack/react-router', () => ({
  Link: (props: { children?: React.ReactNode }) => <a>{props.children}</a>,
}))

describe('DeveloperStart', () => {
  it('shows the command only for steps still open', async () => {
    vi.stubGlobal('fetch', () =>
      Promise.resolve(
        Response.json({
          steps: [
            { id: 'cli', done: true, command: 'cli-login' },
            { id: 'preview', done: false, command: 'cli-preview' },
          ],
          apps: [],
          apps_total: 0,
        }),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <DeveloperStart />
      </QueryClientProvider>,
    )
    expect(await screen.findByText(/cli-preview/)).toBeTruthy()
    expect(screen.queryByText(/cli-login/)).toBeNull()
    vi.unstubAllGlobals()
  })
})
