import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { toast } from '@/components/ui/toast'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { TransferCard } from './TransferCard'

vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))

afterEach(() => vi.unstubAllGlobals())

const transfer = {
  node_id: 'n1',
  tracked: true,
  period_start: '2026-12-01T00:00:00Z',
  period_end: '2027-01-01T00:00:00Z',
  received_bytes: 0,
  sent_bytes: 0,
  used_bytes: 0,
  allowance_gb: 500,
  billing_day: 5,
  direction: 'outbound',
  warn: false,
}

describe('TransferCard plan form', () => {
  it('rejects blank or out of range values and confirms a save', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(Response.json(transfer)))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<TransferCard nodeId="n1" />)

    const allowance = await screen.findByLabelText('Allowance (GB)')
    const day = screen.getByLabelText('Billing day')
    const save = screen.getByRole('button', { name: 'Save' })

    fireEvent.change(allowance, { target: { value: '' } })
    expect(save).toBeDisabled()
    fireEvent.change(allowance, { target: { value: '800' } })
    for (const bad of ['', '0', '29']) {
      fireEvent.change(day, { target: { value: bad } })
      expect(save).toBeDisabled()
    }
    fireEvent.change(day, { target: { value: '28' } })
    fireEvent.click(save)

    await waitFor(() =>
      expect(toast.add).toHaveBeenCalledWith({
        title: 'Saved the allowance',
        type: 'success',
      }),
    )
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining('/transfer'),
      expect.objectContaining({
        method: 'PUT',
        body: JSON.stringify({
          allowance_gb: 800,
          billing_day: 28,
          direction: 'outbound',
        }),
      }),
    )
  })
})
