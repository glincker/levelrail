import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { SelfUpgradeAttempt } from '@/queries/selfUpgrade'
import { FailureActions } from './FailureActions'

vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => true }))

const attempt = {
  id: 'upg_1',
  failure: { cause: 'unknown', cli: 'upgrade retry' },
} as unknown as SelfUpgradeAttempt

describe('FailureActions', () => {
  it('shows the CLI recovery command without opening anything', () => {
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <FailureActions attempt={attempt} />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(screen.getByText(/upgrade retry upg_1/)).toBeVisible()
    expect(screen.getByRole('button', { name: /copy/i })).toBeVisible()
  })

  it('offers updating without the restore check behind a confirm', () => {
    const failed = {
      id: 'upg_2',
      failure: { cause: 'restore_check_failed', retryable: true },
    } as unknown as SelfUpgradeAttempt
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <FailureActions attempt={failed} />
        </QueryClientProvider>
      </AllI18n>,
    )
    fireEvent.click(
      screen.getByRole('button', { name: /without the restore check/i }),
    )
    expect(screen.getByText(/not test-restored first/i)).toBeVisible()
  })
})
