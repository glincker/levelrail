import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import ScopedRunSheet from './ScopedRunSheet'

const opened: string[] = []

class FakeEventSource {
  onerror: (() => void) | null = null
  constructor(url: string) {
    opened.push(url)
  }
  addEventListener() {}
  close() {}
}

afterEach(() => vi.unstubAllGlobals())

describe('ScopedRunSheet', () => {
  it('follows the run events of its owner once', async () => {
    vi.stubGlobal('EventSource', FakeEventSource)
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json({
            id: 'r1',
            pipeline_name: 'nightly',
            number: 1,
            status: 'running',
            jobs: [],
          }),
        ),
      ),
    )
    const client = new QueryClient()
    const sheet = () => (
      <QueryClientProvider client={client}>
        <ScopedRunSheet
          owner={{ kind: 'project', id: 'p1' }}
          runId="r1"
          onClose={() => {}}
          onRunChange={() => {}}
        />
      </QueryClientProvider>
    )
    const view = render(sheet())
    await screen.findByText('nightly #1')
    view.rerender(sheet())
    expect(opened).toHaveLength(1)
    expect(opened[0]).toContain(
      '/api/v1/projects/p1/scoped-pipeline-runs/r1/logs/stream',
    )
  })
})
