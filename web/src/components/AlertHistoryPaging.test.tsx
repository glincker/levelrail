import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AlertHistoryTable } from './AlertHistoryTable'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

function entry(n: number) {
  return {
    id: `h${String(n)}`,
    at: new Date(Date.UTC(2026, 8, 1, 0, 0, 100 - n)).toISOString(),
    rule_id: 'r1',
    rule_name: `rule ${String(n)}`,
    rule_kind: 'custom',
    event: 'resolved',
    outcome: 'sent',
  }
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AlertHistoryTable paging', () => {
  it('loads older entries before the oldest one and then hides the button', async () => {
    const user = userEvent.setup()
    const first = Array.from({ length: 50 }, (_, i) => entry(i))
    const urls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        urls.push(url)
        return Promise.resolve({
          ok: true,
          status: 200,
          json: () =>
            Promise.resolve(url.includes('before=') ? [entry(50)] : first),
        } as unknown as Response)
      }),
    )
    renderWithQueryI18n(<AlertHistoryTable />)

    await user.click(await screen.findByRole('button', { name: 'Load older' }))

    expect(await screen.findByText('rule 50')).toBeInTheDocument()
    expect(urls[1]).toContain(
      `before=${encodeURIComponent(first[49]?.at ?? '')}`,
    )
    expect(screen.getAllByText('rule 49')).toHaveLength(1)
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Load older' })).toBeNull()
    })
  })
})
