import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { EnvironmentResource } from '../types/environment'
import { EnvironmentServiceDrift } from './EnvironmentServiceDrift'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('EnvironmentServiceDrift', () => {
  it('shows the error with Retry and recovers', async () => {
    let status = 500
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: status === 200,
          status,
          json: () => Promise.resolve(status === 200 ? [] : { error: 'boom' }),
        } as unknown as Response),
      ),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <EnvironmentServiceDrift
            projectId="p1"
            a={{ id: 'a', name: 'staging' } as EnvironmentResource}
            b={{ id: 'b', name: 'prod' } as EnvironmentResource}
          />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(
      await screen.findByText('Could not load the service comparison'),
    ).toBeInTheDocument()
    status = 200
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(
      await screen.findByText('No services in either environment.'),
    ).toBeInTheDocument()
  })
})
