import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DeployRefLine } from './DeployRefLine'
import { createTestQueryClient } from '@/test/testQueryClient'

describe('DeployRefLine', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('names the target by release and commit subject', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: true,
          status: 200,
          headers: new Headers(),
          json: () =>
            Promise.resolve([
              {
                id: 'd1',
                image: 'app:1',
                commit_sha: 'abcdef123456',
                commit_message: 'fix: login loop\n\nbody',
                status: 'succeeded',
                started_at: '2026-01-01T00:00:00Z',
              },
            ]),
        } as unknown as Response),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <DeployRefLine appName="api" deployId="d1" label="Going back to" />
      </QueryClientProvider>,
    )
    expect(await screen.findByText('fix: login loop')).toBeInTheDocument()
    expect(screen.getByText('abcdef1')).toBeInTheDocument()
    expect(screen.getByText('Going back to')).toBeInTheDocument()
  })
})
