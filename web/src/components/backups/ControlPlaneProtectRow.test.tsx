import { screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import '@/test/allI18n'
import { ControlPlaneProtectRow } from './ControlPlaneProtectRow'

function stub(res: Response) {
  const fetchMock = vi.fn(() => Promise.resolve(res.clone()))
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ControlPlaneProtectRow', () => {
  it('links to setup when the off-box copy is off', async () => {
    stub(Response.json({ enabled: false }))
    await renderInRouter(<ControlPlaneProtectRow onNavigate={vi.fn()} />)
    expect(await screen.findByRole('link', { name: 'Set up' })).toHaveAttribute(
      'href',
      '/settings/control-plane-backup#offbox',
    )
  })

  it.each([
    ['on', Response.json({ enabled: true })],
    ['unreadable', Response.json({ error: 'no' }, { status: 403 })],
  ])('stays hidden when the copy is %s', async (_name, res) => {
    const fetchMock = stub(res)
    await renderInRouter(<ControlPlaneProtectRow onNavigate={vi.fn()} />)
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(screen.queryByRole('link')).toBeNull()
  })
})
