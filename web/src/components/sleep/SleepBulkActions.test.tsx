import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AllI18n } from '../../test/allI18n'
import type { SleepBulkPlan, SleepBulkRequest } from '../../queries/sleepBulk'
import { SleepBulkActions } from './SleepBulkActions'

const plan: SleepBulkPlan = {
  action: 'sleep',
  applied: false,
  plan_hash: 'abc',
  items: [
    { kind: 'app', name: 'web', wave: 1, status: 'ready', reasons: [] },
    {
      kind: 'database',
      name: 'main',
      wave: 2,
      status: 'blocked',
      reasons: [{ code: 'in_use', detail: 'another app is awake' }],
      hidden_dependents: 2,
    },
  ],
}
const applySleepBulk = vi.fn<(req: SleepBulkRequest) => Promise<SleepBulkPlan>>(
  () => Promise.resolve({ ...plan, applied: true }),
)
vi.mock('../../queries/sleepBulk', () => ({
  planSleepBulk: () => Promise.resolve(plan),
  applySleepBulk: (req: SleepBulkRequest) => applySleepBulk(req),
}))

describe('SleepBulkActions', () => {
  it('shows the dry run before applying with its plan hash', async () => {
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <SleepBulkActions
            apps={['web']}
            databases={['main']}
            onApplied={() => undefined}
          />
        </QueryClientProvider>
      </AllI18n>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Sleep' }))
    await screen.findByText('another app is awake')
    expect(screen.getByText(/2 apps you cannot view/)).toBeTruthy()
    expect(applySleepBulk).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Sleep 1 item' }))
    await waitFor(() =>
      expect(applySleepBulk).toHaveBeenCalledWith(
        expect.objectContaining({ expected_plan_hash: 'abc' }),
      ),
    )
  })
})
