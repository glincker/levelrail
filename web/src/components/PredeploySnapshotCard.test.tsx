import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'
import { PredeploySnapshotCard } from './PredeploySnapshotCard'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('PredeploySnapshotCard', () => {
  it('offers a retry when the backup targets fail to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          String(url).includes('/predeploy-snapshot')
            ? Response.json({ mode: 'on', target_id: '' })
            : Response.json({ error: 'boom' }, { status: 500 }),
        ),
      ),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <PredeploySnapshotCard appName="web" />
        </QueryClientProvider>
      </AllI18n>,
    )

    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
  })
})
