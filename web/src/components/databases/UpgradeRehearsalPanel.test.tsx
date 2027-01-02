import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { createTestQueryClient } from '@/test/testQueryClient'
import i18n from '../../i18n'
import en from '../../locales/en/upgradeRehearsal.json'
import { UpgradeRehearsalPanel } from './UpgradeRehearsalPanel'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

i18n.addResourceBundle('en', 'upgradeRehearsal', en)

const fetchMock = vi.fn<typeof fetch>()

function reply(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status })
}

function renderPanel() {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <UpgradeRehearsalPanel name="orders" />
    </QueryClientProvider>,
  )
}

describe('UpgradeRehearsalPanel', () => {
  beforeEach(() => {
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })

  it('stays hidden when rehearsals are not configured', async () => {
    fetchMock.mockResolvedValue(reply(501, { error: 'not configured' }))
    renderPanel()
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(screen.queryByText('Upgrade rehearsal')).not.toBeInTheDocument()
  })

  it('shows why a rehearsal was refused', async () => {
    fetchMock.mockImplementation((_url, init) =>
      Promise.resolve(
        init?.method === 'POST'
          ? reply(200, {
              database: 'orders',
              from_version: '15',
              to_version: '16',
              status: 'refused',
              refusals: [{ code: 'no_backup', reason: 'there is no backup' }],
              started_at: '2026-12-01T00:00:00Z',
            })
          : reply(404, { error: 'no rehearsal of this database has run' }),
      ),
    )
    renderPanel()
    await userEvent.type(await screen.findByLabelText('Target version'), '16')
    await userEvent.click(
      screen.getByRole('button', { name: 'Start rehearsal' }),
    )
    expect(await screen.findByText('there is no backup')).toBeInTheDocument()
  })
})
