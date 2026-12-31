import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AppVolumesEditor } from './AppVolumesEditor'

vi.mock('../hooks/useRestartRequiredToast', () => ({
  useRestartRequiredToast: () => vi.fn(),
}))

afterEach(() => vi.unstubAllGlobals())

describe('declared image volumes', () => {
  it('fills the form from a chip', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              checks: [{ id: 'image_volume:/var/lib/postgresql/data' }],
            }),
          ),
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <AppVolumesEditor appName="db" volumes={[]} />
        </AllI18n>
      </QueryClientProvider>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: /postgresql/ }),
    )
    expect(screen.getByLabelText<HTMLInputElement>('Mount path').value).toBe(
      '/var/lib/postgresql/data',
    )
  })
})
