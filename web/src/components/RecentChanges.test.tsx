import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../i18n'
import { RecentChanges } from './RecentChanges'
import { createTestQueryClient } from '@/test/testQueryClient'

function stubStatus(status: number) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response(JSON.stringify({ error: 'boom' }), { status }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderChanges() {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <RecentChanges app="web" />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RecentChanges', () => {
  it('shows the load error with a retry', async () => {
    const fetchMock = stubStatus(500)
    renderChanges()
    const retry = await screen.findByRole('button', { name: 'Retry' })
    await userEvent.click(retry)
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(2)
    })
  })

  it('stays hidden when the server has no changes endpoint', async () => {
    stubStatus(404)
    const { container } = renderChanges()
    await waitFor(() => {
      expect(container).toBeEmptyDOMElement()
    })
  })

  it('says when it cannot tell whether the last change broke the app', async () => {
    const changes = { changes: [], total: 0, window_seconds: 1800 }
    const guard = {
      revision: 4,
      verdict: 'cannot_tell',
      final: true,
      message: 'too little traffic',
    }
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(url.endsWith('/change-guard') ? guard : changes),
          ),
        ),
      ),
    )
    renderChanges()
    expect(await screen.findByTestId('change-guard')).toHaveTextContent(
      'Cannot tell whether config change 4 broke this app.',
    )
  })
})
