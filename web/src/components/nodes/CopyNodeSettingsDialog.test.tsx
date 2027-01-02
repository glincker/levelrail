import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'
import { CopyNodeSettingsDialog } from './CopyNodeSettingsDialog'
import type { NodeResource } from '../../types/nodeDetail'

function failingFetch() {
  return vi.fn(() =>
    Promise.resolve(Response.json({ error: 'boom' }, { status: 500 })),
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

const target: NodeResource = {
  id: 'node-1',
  name: 'worker-1',
  status: 'online',
  schedulable: true,
  accepts_app_workloads: true,
  accepts_build_workloads: true,
  created_at: '2026-01-01T00:00:00Z',
  is_local: false,
}

describe('CopyNodeSettingsDialog', () => {
  it('does not call a failed node list "no other nodes"', async () => {
    vi.stubGlobal('fetch', failingFetch())
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <CopyNodeSettingsDialog target={target} onClose={() => {}} />
        </QueryClientProvider>
      </AllI18n>,
    )

    expect(
      (await screen.findAllByRole('button', { name: 'Retry' })).length,
    ).toBeGreaterThan(0)
  })
})
