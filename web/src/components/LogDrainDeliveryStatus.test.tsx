import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../i18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { LogDrainDeliveryStatus } from './LogDrainDeliveryStatus'

describe('LogDrainDeliveryStatus', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows the error, lines lost and an edit button when failing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              delivery: {
                state: 'failing',
                last_error: 'connection refused',
                dropped_lines: 12,
              },
            }),
          ),
        ),
      ),
    )
    const onEdit = vi.fn()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <LogDrainDeliveryStatus appName="web" onEdit={onEdit} />
      </QueryClientProvider>,
    )
    expect(await screen.findByText('connection refused')).toBeTruthy()
    expect(screen.getByText(/12/)).toBeTruthy()
    await userEvent.click(screen.getByRole('button'))
    expect(onEdit).toHaveBeenCalled()
  })
})
