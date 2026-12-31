import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { MaintenanceWindowsPanel } from './MaintenanceWindowsPanel'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

const stored = {
  id: 'mw_1',
  name: 'weekly',
  cron: '0 1 * * 1',
  duration: '1h',
  timezone: 'UTC',
  scope: 'all',
  enabled: true,
}

function stubApi() {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input instanceof Request ? input.url : input.toString()
      let body: unknown = {}
      if (init?.method === 'POST') body = { ...stored, id: 'mw_2' }
      else if (url.includes('maintenance')) body = [stored]
      return Promise.resolve(new Response(JSON.stringify(body)))
    }),
  )
}

async function closed() {
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
}

describe('MaintenanceWindowsPanel dialogs', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('opens empty again after a create', async () => {
    const user = userEvent.setup()
    stubApi()
    renderWithQueryI18n(<MaintenanceWindowsPanel />)

    await user.click(screen.getByRole('button', { name: /new window/i }))
    await user.type(await screen.findByLabelText('Name'), 'a')
    await user.click(screen.getByRole('button', { name: /save window/i }))
    await closed()
    await user.click(screen.getByRole('button', { name: /new window/i }))

    expect(await screen.findByLabelText('Name')).toHaveValue('')
    expect(screen.getByLabelText('Starts (cron)')).toHaveValue('0 3 * * 0')
  })

  it('keeps saved targets on edit and clears them on a scope change', async () => {
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : input.toString()
        let body: unknown = []
        if (url.includes('maintenance')) {
          body = [{ ...stored, scope: 'app', targets: ['gone'] }]
        }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    renderWithQueryI18n(<MaintenanceWindowsPanel />)

    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    expect(await screen.findByRole('checkbox', { name: /gone/ })).toBeChecked()
    await user.click(screen.getByRole('combobox', { name: 'Applies to' }))
    await user.click(
      await screen.findByRole('option', { name: 'specific nodes' }),
    )

    expect(
      screen.queryByRole('checkbox', { name: /gone/ }),
    ).not.toBeInTheDocument()
  })

  it('shows stored values again after a cancelled edit', async () => {
    const user = userEvent.setup()
    stubApi()
    renderWithQueryI18n(<MaintenanceWindowsPanel />)

    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    const cron = await screen.findByLabelText('Starts (cron)')
    await user.clear(cron)
    await user.type(cron, '5 5 * * *')
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    await closed()
    await user.click(screen.getByRole('button', { name: 'Edit' }))

    expect(await screen.findByLabelText('Starts (cron)')).toHaveValue(
      stored.cron,
    )
  })
})

describe('MaintenanceWindowsPanel calendar feed', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  function stubFeed(active: boolean) {
    const writes: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : input.toString()
        if (init?.method && init.method !== 'GET') writes.push(init.method)
        const body = url.includes('calendar-feed')
          ? { active, path: '/feed/x' }
          : []
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    return writes
  }

  it.each([
    ['New link', 'POST'],
    ['Revoke', 'DELETE'],
  ])('sends nothing for %s until confirmed', async (button, method) => {
    const user = userEvent.setup()
    const writes = stubFeed(true)
    renderWithQueryI18n(<MaintenanceWindowsPanel />)

    await user.click(await screen.findByRole('button', { name: button }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('stops updating')
    expect(writes).toEqual([])
    await user.click(within(dialog).getByRole('button', { name: button }))

    await waitFor(() => {
      expect(writes).toEqual([method])
    })
  })

  it('creates the first link without a confirm', async () => {
    const user = userEvent.setup()
    const writes = stubFeed(false)
    renderWithQueryI18n(<MaintenanceWindowsPanel />)

    await user.click(await screen.findByRole('button', { name: 'Create link' }))

    await waitFor(() => {
      expect(writes).toEqual(['POST'])
    })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})
