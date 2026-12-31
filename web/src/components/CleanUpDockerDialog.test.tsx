import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { toast } from '@/components/ui/toast'
import { createTestQueryClient } from '@/test/testQueryClient'
import { CleanUpDockerDialog } from './CleanUpDockerDialog'
import '../test/allI18n'

vi.mock('@/components/ui/toast', () => ({
  toast: { add: vi.fn() },
}))

describe('CleanUpDockerDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('says what failed when a clean up finishes with issues', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockImplementation(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              containers_removed: ['old-web-1'],
              images_removed: [],
              volumes_removed: [],
              containers_reclaimed_bytes: 0,
              images_reclaimed_bytes: 0,
              volumes_reclaimed_bytes: 0,
              build_cache_reclaimed_bytes: 0,
              errors: ['volumes: in use'],
            }),
            { status: 200 },
          ),
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <CleanUpDockerDialog />
      </QueryClientProvider>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Clean up now' }))
    const buttons = await screen.findAllByRole('button', {
      name: 'Clean up now',
    })
    expect(await screen.findByText('old-web-1')).toBeInTheDocument()
    await userEvent.click(buttons.at(-1) as HTMLElement)
    await waitFor(() => {
      expect(toast.add).toHaveBeenCalledWith(
        expect.objectContaining({ description: 'volumes: in use' }),
      )
    })
  })
})
