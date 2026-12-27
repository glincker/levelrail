import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { CloudInstance } from '../../types/cloudAccounts'
import { ResizeInstanceDialog } from './ResizeInstanceDialog'

const inst: CloudInstance = {
  id: 'i-1',
  name: 'web-1',
  region: 'eu-west-1',
  state: 'running',
  raw_state: 'running',
  shape: 't3.small',
  created_at: '2026-01-01T00:00:00Z',
  tags: {},
  managed: true,
  read_only: false,
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('ResizeInstanceDialog', () => {
  it('prices the new AWS type against the current one', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        await Promise.resolve()
        const monthly = url.includes('t3.medium') ? 30 : 15
        return new Response(JSON.stringify({ monthly, currency: 'USD' }), {
          status: 200,
        })
      }),
    )
    renderWithQueryI18n(
      <ResizeInstanceDialog
        instance={inst}
        provider="aws"
        priceAccountId="a1"
        byType
        pending={false}
        error={null}
        onOpenChange={vi.fn()}
        onSubmit={vi.fn()}
      />,
    )
    await userEvent.type(
      screen.getByLabelText('New instance type'),
      't3.medium',
    )
    expect(
      await screen.findByText(
        '$15.00 a month more than t3.small',
        {},
        { timeout: 3000 },
      ),
    ).toBeTruthy()
  })

  it('starts empty for another instance when keyed by id', async () => {
    const dialog = (i: CloudInstance) => (
      <ResizeInstanceDialog
        key={i.id}
        instance={i}
        provider="hetzner"
        byType
        pending={false}
        error={null}
        onOpenChange={vi.fn()}
        onSubmit={vi.fn()}
      />
    )
    const view = render(<AllI18n>{dialog(inst)}</AllI18n>)
    await userEvent.type(screen.getByLabelText('New instance type'), 'cx32')
    view.rerender(<AllI18n>{dialog({ ...inst, id: 'i-2' })}</AllI18n>)
    expect(screen.getByLabelText('New instance type')).toHaveValue('')
    expect(screen.getByRole('button', { name: 'Resize' })).toBeDisabled()
  })
})
