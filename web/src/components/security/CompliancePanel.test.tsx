import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse } from '@/test/newAppFixtures'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { CompliancePanel } from './CompliancePanel'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

afterEach(() => vi.unstubAllGlobals())

describe('CompliancePanel access review', () => {
  it.each([
    ['Due in days', 'abc', 'Enter a whole number of days, 1 or more.'],
    ['Due in days', '', 'Enter a whole number of days, 1 or more.'],
    [
      'Repeat every days (0 for on demand)',
      'abc',
      'Enter a whole number of days, or 0 for on demand.',
    ],
  ])('refuses %s "%s" and sends nothing', async (label, value, message) => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(jsonResponse([])))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<CompliancePanel />)
    const input = screen.getByLabelText(label)
    await userEvent.clear(input)
    if (value) await userEvent.type(input, value)
    await userEvent.click(screen.getByRole('button', { name: 'Start review' }))
    expect(screen.getByText(message)).toBeInTheDocument()
    expect(input).toHaveAttribute('aria-invalid', 'true')
    expect(
      fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST'),
    ).toHaveLength(0)
  })
})
