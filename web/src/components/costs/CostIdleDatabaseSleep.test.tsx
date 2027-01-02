import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { CostIdleDatabaseSleep } from './CostIdleDatabaseSleep'

async function openConfirm(
  eligible: boolean,
  blockers: { code: string; detail: string }[],
) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            name: 'pg',
            sleeping: false,
            stopped: false,
            eligible,
            blockers,
          }),
          { status: 200 },
        ),
      ),
    ),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AllI18n>
        <CostIdleDatabaseSleep name="pg" />
      </AllI18n>
    </QueryClientProvider>,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Sleep pg' }))
  return screen.findByRole('button', { name: 'Sleep' })
}

describe('CostIdleDatabaseSleep', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('lists what blocks sleep and disables Sleep', async () => {
    const confirm = await openConfirm(false, [
      { code: 'linked_apps_running', detail: 'used by shop' },
    ])
    expect(await screen.findByText('used by shop')).toBeTruthy()
    expect(confirm).toHaveProperty('disabled', true)
  })

  it('enables Sleep when the database is eligible', async () => {
    const confirm = await openConfirm(true, [])
    await waitFor(() => expect(confirm).toHaveProperty('disabled', false))
  })
})
