import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'
import { StandaloneTargetPicker } from './StandaloneTargetPicker'

describe('StandaloneTargetPicker', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows a load error instead of saying there are no containers', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new Error('down'))),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <StandaloneTargetPicker
            draft={{
              mode: 'container',
              port: '',
              address: '',
              url: '',
              app: '',
              appPort: '',
              container: '',
              containerPort: '',
            }}
            onChange={vi.fn()}
          />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
    expect(screen.queryByText('No running containers found.')).toBeNull()
  })
})
