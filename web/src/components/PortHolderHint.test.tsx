import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { PortHolderHint } from './PortHolderHint'

const reason = 'port 8080 on the target node is already in use by app web'

function stubFetch() {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response(
        JSON.stringify({
          status: 'fail',
          checks: [{ id: 'host_port', name: 'x', status: 'fail', reason }],
        }),
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function show(port: string, savedPort?: number) {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <PortHolderHint port={port} savedPort={savedPort} />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('PortHolderHint', () => {
  it('names the holder of a taken port', async () => {
    stubFetch()
    show('8080')
    expect(await screen.findByText(reason, {}, { timeout: 2000 })).toBeTruthy()
  })

  it('does not ask about the port already saved', async () => {
    const fetchMock = stubFetch()
    show('8080', 8080)
    await new Promise((r) => setTimeout(r, 700))
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
