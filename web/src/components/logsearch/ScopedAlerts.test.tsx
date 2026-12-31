import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { ScopedAlerts } from './ScopedAlerts'

describe('ScopedAlerts', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('preselects the only channel and keeps none choosable', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : input.toString()
        return Promise.resolve(
          Response.json(
            url.includes('notification-channels')
              ? [{ id: 'c1', name: 'Team', kind: 'slack' }]
              : [],
          ),
        )
      }),
    )
    const user = userEvent.setup()
    renderWithQueryI18n(<ScopedAlerts query="boom" level="" source="app" />)
    await user.click(await screen.findByRole('button'))
    await screen.findByRole('option', { name: 'Team' })
    const select = screen
      .getByRole('option', { name: 'Team' })
      .closest('select') as HTMLSelectElement
    expect(select).toHaveValue('c1')
    await user.selectOptions(select, '')
    expect(select).toHaveValue('')
  })
})
