import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse } from '@/test/newAppFixtures'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { NetworkDevice } from '../../queries/networkDevices'
import { SnmpPanel } from './SnmpPanel'

const DEVICE = { id: 'dev_1', name: 'switch' } as NetworkDevice

const REPORT = {
  configured: false,
  uptime_seconds: 0,
  interfaces: [],
  supplies: [],
  temperatures: [],
}

afterEach(() => vi.unstubAllGlobals())

describe('SnmpPanel', () => {
  it('sends one save while the device has not answered', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      init?.method === 'PUT'
        ? new Promise<Response>(() => {})
        : Promise.resolve(jsonResponse(REPORT)),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<SnmpPanel devices={[DEVICE]} />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Set up SNMP' }),
    )
    await userEvent.type(screen.getByLabelText('Community'), 'public')
    const save = screen.getByRole('button', { name: 'Save' })
    await userEvent.click(save)
    await waitFor(() => expect(save).toBeDisabled())
    await userEvent.click(save)
    expect(
      fetchMock.mock.calls.filter(([, init]) => init?.method === 'PUT'),
    ).toHaveLength(1)
  })
})
