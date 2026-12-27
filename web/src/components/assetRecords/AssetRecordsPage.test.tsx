import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import { AssetRecordsPage } from './AssetRecordsPage'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => true }))

afterEach(() => vi.unstubAllGlobals())

const items = [
  {
    kind: 'server',
    id: 'n1',
    name: 'web-one',
    warranty_until: '2026-01-01',
    warranty_status: 'ended',
  },
  { kind: 'device', id: 'd1', name: 'switch-one' },
]

describe('AssetRecordsPage', () => {
  it('filters rows by warranty chip', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify({ items })))),
    )
    await renderInRouter(<AssetRecordsPage />)
    expect(await screen.findByText('web-one')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: /^Ended/ }))
    expect(screen.queryByText('switch-one')).not.toBeInTheDocument()
    expect(screen.getByText('web-one')).toBeInTheDocument()
  })
})
