import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { pageViolations } from './pageHarness'

vi.mock('@/components/HelpLink', () => ({ HelpLink: () => null }))

const APP = {
  name: 'web',
  image: 'nginx:1.27',
  port: 80,
  replicas: 1,
  domains: [],
  status: { label: 'Running', variant: 'success' },
}

describe('apps list selection', () => {
  it('clears ticks when the search changes', async () => {
    const { Route } = await import('../routes/apps/index')
    await pageViolations(
      Route,
      (root) => root.querySelector('[aria-label="Select web"]') !== null,
      {
        path: '/apps/',
        fixtures: [[/\/api\/v1\/apps$/, [APP]]],
      },
    )
    const user = userEvent.setup()
    const box = () => screen.getByRole('checkbox', { name: 'Select web' })
    await user.click(box())
    expect(box()).toBeChecked()
    await user.type(screen.getByLabelText('Search apps'), 'we')
    await waitFor(() => expect(box()).not.toBeChecked())
  }, 60000)
})
