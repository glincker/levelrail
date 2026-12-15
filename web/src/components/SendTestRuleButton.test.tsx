import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SendTestRuleButton } from './SendTestRuleButton'
import { toast } from '@/components/ui/toast'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

vi.mock('@/components/ui/toast', () => ({
  toast: { add: vi.fn() },
}))

describe('SendTestRuleButton', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.mocked(toast.add).mockReset()
  })

  it('posts a test for the rule', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn<
      (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>
    >(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve({ rule_id: 'r1', outcome: 'delivered', test: true }),
      } as unknown as Response),
    )
    vi.stubGlobal('fetch', fetchMock)

    renderWithQueryI18n(
      <SendTestRuleButton appName="web" ruleId="r1" ruleName="high cpu" />,
    )
    await user.click(
      screen.getByRole('button', { name: /test notification for high cpu/i }),
    )

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/web/alerts/r1/test',
        expect.objectContaining({ method: 'POST' }),
      )
    })
  })

  it('names the channels a routed test did not reach', async () => {
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: true,
          status: 200,
          json: () =>
            Promise.resolve({
              rule_id: 'r1',
              outcome: 'delivered',
              test: true,
              targets: [
                { channel_id: 'c1', name: 'ops slack', outcome: 'delivered' },
                { channel_id: 'c2', name: 'pager', outcome: 'failed' },
              ],
            }),
        } as unknown as Response),
      ),
    )

    renderWithQueryI18n(
      <SendTestRuleButton appName="web" ruleId="r1" ruleName="high cpu" />,
    )
    await user.click(
      screen.getByRole('button', { name: /test notification for high cpu/i }),
    )

    await waitFor(() => {
      expect(toast.add).toHaveBeenCalledWith(
        expect.objectContaining({
          type: 'warning',
          description: 'Reached 1 of 2 channels. Not reached: pager',
        }),
      )
    })
  })
})
