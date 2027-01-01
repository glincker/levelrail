import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DeployNotifyTargetsPanel } from './DeployNotifyTargetsPanel'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DeployNotifyTargetsPanel', () => {
  it('does not show a target whose channel was deleted as enabled', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json([{ id: 't1', resource_id: 'app:web', enabled: true }]),
        ),
      ),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <DeployNotifyTargetsPanel appName="web" />
        </QueryClientProvider>
      </AllI18n>,
    )

    expect(
      (await screen.findAllByText('Not configured')).length,
    ).toBeGreaterThan(0)
    expect(screen.queryByText('Enabled')).not.toBeInTheDocument()
  })
  it('offers a retry when the targets fail to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(Response.json({ error: 'boom' }, { status: 500 })),
      ),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <DeployNotifyTargetsPanel appName="web" />
        </QueryClientProvider>
      </AllI18n>,
    )

    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
  })
})
