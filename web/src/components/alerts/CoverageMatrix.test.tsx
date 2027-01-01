import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { CoverageMatrix } from './CoverageMatrix'

const mutate = vi.fn()
let root = true

vi.mock('../../hooks/useIsRoot', () => ({
  useRootAnswer: () => ({ root }),
}))
vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children?: React.ReactNode }) => (
    <a href="/">{children}</a>
  ),
}))
vi.mock('../../queries/notificationChannels', () => ({
  useNotificationChannelsOptional: () => ({
    isPending: false,
    data: [{ id: 'ch1', name: 'Ops' }],
  }),
}))
vi.mock('../../queries/alertCoverage', () => ({
  useEnableCoverage: () => ({ mutate, isPending: false, isError: false }),
  useAlertCoverage: () => ({
    isPending: false,
    isError: false,
    data: {
      failures: ['down'],
      silent: 0,
      off: 2,
      rows: [
        {
          type: 'app',
          name: 'web',
          cells: [{ failure: 'down', state: 'off', kind: 'app_unhealthy' }],
        },
        {
          type: 'database',
          name: 'pg',
          cells: [
            {
              failure: 'down',
              state: 'off',
              kind: 'database_down',
              default_rule_id: 'default-database-down',
            },
          ],
        },
      ],
    },
  }),
}))

describe('CoverageMatrix', () => {
  it('enables a gap with the chosen channel in one click', () => {
    root = true
    renderWithQueryI18n(<CoverageMatrix />)
    fireEvent.click(screen.getByRole('button', { name: /web/ }))
    expect(mutate).toHaveBeenCalledWith(
      expect.objectContaining({ channelId: 'ch1' }),
    )
  })

  it('offers database alerts to root only', () => {
    root = false
    renderWithQueryI18n(<CoverageMatrix />)
    expect(screen.queryByRole('button', { name: /pg/ })).toBeNull()
    expect(screen.getByRole('button', { name: /web/ })).toBeTruthy()
  })
})
