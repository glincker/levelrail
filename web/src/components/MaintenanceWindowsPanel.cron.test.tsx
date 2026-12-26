import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { MaintenanceWindowsPanel } from './MaintenanceWindowsPanel'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

describe('MaintenanceWindowsPanel cron', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('blocks saving a bad expression', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('[]'))),
    )
    const user = userEvent.setup()
    renderWithQueryI18n(<MaintenanceWindowsPanel />)
    await user.click(screen.getByRole('button', { name: /new window/i }))
    const cron = await screen.findByLabelText('Starts (cron)')
    await user.clear(cron)
    await user.type(cron, 'nope')
    expect(screen.getByRole('button', { name: /save window/i })).toBeDisabled()
  })
})
