import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { HealthTimeline } from './HealthTimeline'

const refetch = vi.fn()

vi.mock('../ApiErrorAlert', () => ({ ApiErrorAlert: () => null }))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../../i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (k: string) => k,
}))
vi.mock('../../queries/selfHeal', () => ({
  useAppProbes: () => ({
    data: undefined,
    dataUpdatedAt: 0,
    isError: true,
    error: new Error('probes down'),
    refetch,
  }),
}))
vi.mock('../../queries/appTimeline', () => ({
  useAppTimeline: () => ({ data: undefined }),
}))

describe('HealthTimeline', () => {
  it('shows the load error with retry instead of nothing', async () => {
    render(<HealthTimeline name="web" />)
    expect(screen.getByText('health.title')).toBeTruthy()
    await userEvent.click(
      screen.getByRole('button', { name: 'routeError.unreachable.retry' }),
    )
    expect(refetch).toHaveBeenCalled()
  })
})
