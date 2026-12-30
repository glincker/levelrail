import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AutoscaleForm } from './AutoscaleForm'

describe('AutoscaleForm with a queue', () => {
  it('prefills the queue and says why it cannot be read', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              databases: [{ name: 'cache', state: 'unreadable', queues: [] }],
            }),
            { status: 200 },
          ),
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <AutoscaleForm
            appName="shop"
            initialQueue="queue:cache/emails"
            policy={null}
            pending={false}
            serverError={null}
            onSave={vi.fn()}
            onCancel={vi.fn()}
          />
        </AllI18n>
      </QueryClientProvider>,
    )
    expect(await screen.findByText(/could not be read/)).toBeTruthy()
    expect(screen.getByLabelText('Queue')).toHaveValue('queue:cache/emails')
  })
})
