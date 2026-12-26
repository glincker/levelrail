import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { MigrationHub } from './MigrationHub'

const h = vi.hoisted(() => ({ forget: vi.fn() }))

vi.mock('react-i18next', async (orig) => ({
  ...(await orig<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('./MigrationHubInventory', () => ({
  MigrationHubInventory: () => null,
}))
vi.mock('../queries/migrationHub', () => ({
  useDeleteHubSession: () => ({ mutate: h.forget }),
  useHubSessions: () => ({ data: [{ id: 's1' }] }),
  useHubSession: () => ({
    data: { id: 's1', host: 'old.test', step: 'inventory', running: false },
  }),
}))

describe('MigrationHub', () => {
  it('forgets a session only after confirming', () => {
    render(<MigrationHub />)
    fireEvent.click(screen.getByRole('button', { name: 'hub.forget' }))
    expect(h.forget).not.toHaveBeenCalled()
    fireEvent.click(
      screen.getAllByRole('button', { name: 'hub.forget' }).at(-1)!,
    )
    expect(h.forget).toHaveBeenCalled()
  })
})
