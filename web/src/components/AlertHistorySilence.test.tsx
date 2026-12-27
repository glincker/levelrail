import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AlertHistoryTable } from './AlertHistoryTable'
import { renderInRouter } from '@/test/renderInRouter'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AlertHistoryTable silence', () => {
  it('offers to silence the rule from an expanded app firing', async () => {
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve({
          ok: true,
          status: 200,
          json: () =>
            Promise.resolve(
              url.includes('alert-history')
                ? [
                    {
                      id: 'h1',
                      at: '2026-09-01T00:00:00Z',
                      rule_id: 'r1',
                      rule_name: 'High CPU',
                      rule_kind: 'custom',
                      app: 'shop',
                      event: 'fired',
                      outcome: 'sent',
                    },
                  ]
                : url.includes('/changes')
                  ? { changes: [], total: 0, window_seconds: 1800 }
                  : [],
            ),
        } as unknown as Response),
      ),
    )
    await renderInRouter(<AlertHistoryTable />)

    await user.click(
      await screen.findByRole('button', { name: /what changed before/ }),
    )

    expect(
      screen.getByRole('button', { name: 'Silence High CPU' }),
    ).toBeInTheDocument()
  })
})
