import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { PushSubscription } from '../types/pushSubscription'
import { PushDevicesList } from './PushDevicesList'

afterEach(() => {
  vi.unstubAllGlobals()
})

function setup(initial: PushSubscription[]) {
  let rows = initial
  const deleted: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'DELETE') {
        deleted.push(url)
        rows = []
        return Promise.resolve(new Response(null, { status: 204 }))
      }
      return Promise.resolve(Response.json(rows))
    }),
  )
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <PushDevicesList />
      </QueryClientProvider>
    </AllI18n>,
  )
  return { deleted, user: userEvent.setup() }
}

describe('PushDevicesList', () => {
  it('shows no added date for a zero date', async () => {
    setup([
      {
        id: 'sub-1',
        user_agent: 'Test Phone',
        created_at: '0001-01-01T00:00:00Z',
      },
    ])

    await screen.findByRole('button', { name: 'Remove Test Phone' })
    expect(screen.queryByText(/^Added /)).not.toBeInTheDocument()
  })

  it('removes a device by id only after a confirm', async () => {
    const { deleted, user } = setup([
      {
        id: 'sub-1',
        user_agent: 'Test Phone',
        created_at: '2026-09-01T10:00:00Z',
      },
    ])

    await user.click(
      await screen.findByRole('button', { name: 'Remove Test Phone' }),
    )
    expect(deleted).toHaveLength(0)
    await user.click(screen.getByRole('button', { name: 'Remove device' }))

    expect(await screen.findByText(/No devices yet/)).toBeInTheDocument()
    expect(deleted).toEqual(['/api/v1/settings/push-subscriptions/sub-1'])
  })
})
