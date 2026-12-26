import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '../test/allI18n'
import { ControlPlaneDrOffsite } from './ControlPlaneDrOffsite'

describe('ControlPlaneDrOffsite', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists the bucket only after being opened and flags partial uploads', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify([
          {
            key: 'cp/one.age',
            created_at: '2026-10-01T00:00:00Z',
            size_bytes: 10,
            complete: false,
          },
        ]),
        { status: 200 },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ControlPlaneDrOffsite />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(fetchMock).not.toHaveBeenCalled()
    await userEvent.click(
      screen.getByRole('button', { name: 'Show off-site backups' }),
    )
    expect(await screen.findByText('cp/one.age')).toBeInTheDocument()
    expect(screen.getByText('Incomplete upload')).toBeInTheDocument()
  })
})
