import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '@/test/allI18n'
import { PreviewReplayDialog } from './PreviewReplayDialog'
import { createTestQueryClient } from '@/test/testQueryClient'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('PreviewReplayDialog', () => {
  it('shows the verdict, counts and why a request differs', async () => {
    const side = { status: 200, duration_ms: 5 }
    const body = {
      differs: 1,
      verdict: 'different',
      counts: {
        captured: 4,
        eligible: 3,
        selected: 1,
        replayed: 1,
        compared: 1,
        refused: 0,
        differs: 1,
        slower: 0,
      },
      items: [
        {
          method: 'GET',
          path: '/a',
          live: side,
          preview: side,
          differs: true,
          reasons: ['shape'],
          compared: true,
        },
      ],
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify(body)))),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <PreviewReplayDialog appName="web" prNumber={7} />
      </QueryClientProvider>,
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'Replay live traffic' }),
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'Run comparison' }),
    )
    expect(
      await screen.findByText('The preview behaves differently'),
    ).toBeInTheDocument()
    expect(
      screen.getByText('1 replayed, 1 differ, of 3 eligible'),
    ).toBeInTheDocument()
    expect(screen.getByText('JSON shape differs')).toBeInTheDocument()
  })
})
