import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import { AssetRecordCard } from './AssetRecordCard'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

afterEach(() => vi.unstubAllGlobals())

describe('AssetRecordCard', () => {
  it('shows the warranty warning and opens the editor', async () => {
    const items = [
      {
        kind: 'server',
        id: 'n1',
        name: 'one',
        serial: 'SN-1',
        warranty_until: '2026-01-01',
        warranty_status: 'ended',
      },
    ]
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify({ items })))),
    )
    await renderInRouter(<AssetRecordCard kind="server" id="n1" />)
    expect(await screen.findByText('SN-1')).toBeInTheDocument()
    expect(screen.getByText('Warranty ended on 2026-01-01')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Edit' }))
    expect(screen.getByLabelText('Serial number')).toHaveValue('SN-1')
  })
})
