import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'
import { LbImportDialog } from './LbImportDialog'

afterEach(() => vi.unstubAllGlobals())

describe('LbImportDialog', () => {
  it('posts the pasted file for the named service and closes', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response('{}', { status: 200 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    const onOpenChange = vi.fn()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <LbImportDialog appName="web" open onOpenChange={onOpenChange} />
        </AllI18n>
      </QueryClientProvider>,
    )
    await userEvent.type(screen.getByLabelText('app.yaml'), 'services: x')
    await userEvent.type(screen.getByLabelText(/Service name/), 'api')
    await userEvent.click(screen.getByRole('button', { name: 'Import' }))
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/apps/web/loadbalancer/import?service=api',
      expect.objectContaining({ method: 'POST', body: 'services: x' }),
    )
  })
})
