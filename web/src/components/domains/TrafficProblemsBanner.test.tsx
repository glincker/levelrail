import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { TrafficProblemsBanner } from './TrafficProblemsBanner'

let data: Record<string, unknown> = {}

vi.mock('@tanstack/react-router', () => ({
  Link: ({ to }: { to: string }) => <a href={to}>dns</a>,
}))
vi.mock('../../queries/trafficSummary', () => ({
  useTrafficSummary: () => ({ data }),
}))

const onShow = vi.fn()
const view = () =>
  render(
    <AllI18n>
      <TrafficProblemsBanner onShowNotResolving={onShow} />
    </AllI18n>,
  )

describe('TrafficProblemsBanner', () => {
  it('is hidden at 0', () => {
    data = { domains_not_resolving: 0, unavailable: ['zones_not_delegated'] }
    view()
    expect(screen.queryByRole('status')).toBeNull()
  })

  it('filters unresolved domains and never counts unknown zones as 0', async () => {
    data = { domains_not_resolving: 2, unavailable: ['zones_not_delegated'] }
    view()
    expect(screen.getByRole('status').textContent).toContain('was not checked')
    await userEvent.click(screen.getByRole('button'))
    expect(onShow).toHaveBeenCalled()
  })
})
