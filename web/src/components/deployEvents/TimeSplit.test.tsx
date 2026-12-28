import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { TimeSplit } from './TimeSplit'

const split = {
  total_ms: 100_000,
  work_ms: 20_000,
  wait_ms: 70_000,
  other_ms: 10_000,
  largest_wait: { kind: 'readiness', ms: 70_000 },
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('TimeSplit', () => {
  it('names the largest wait and saves a budget', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (url.endsWith('/timeline'))
        return Promise.resolve(Response.json({ time_split: split }))
      const body = init?.body
        ? (JSON.parse(init.body as string) as { budget_seconds: number })
        : { budget_seconds: 60 }
      return Promise.resolve(Response.json({ app: 'web', ...body }))
    })
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<TimeSplit id="dep_1" app="web" revision="a" />)

    expect(
      await screen.findByText('Largest wait: Readiness (1m 10s)'),
    ).toBeTruthy()
    expect(
      await screen.findByText('This deploy took 40s longer than the budget.'),
    ).toBeTruthy()
    expect(
      screen.getByText(/add a Deploy duration regression alert rule/),
    ).toBeTruthy()
    fireEvent.change(screen.getByLabelText('Time budget (seconds)'), {
      target: { value: '120' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Save budget' }))
    await waitFor(() => {
      expect(screen.getByText('This deploy is within the budget.')).toBeTruthy()
    })
  })
})
