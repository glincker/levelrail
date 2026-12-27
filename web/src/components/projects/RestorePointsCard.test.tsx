import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { RestorePointsCard } from './RestorePointsCard'

const h = vi.hoisted(() => ({ remove: vi.fn() }))

vi.mock('react-i18next', async (orig) => ({
  ...(await orig<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('./RestoreScheduleRow', () => ({ RestoreScheduleRow: () => null }))
vi.mock('../../queries/projectRestorePoints', () => {
  const idle = { mutate: vi.fn(), isPending: false, error: null }
  return {
    isRestorePointBusy: () => false,
    useCreateRestorePoint: () => idle,
    useRestoreRestorePoint: () => idle,
    useDeleteRestorePoint: () => ({ ...idle, mutate: h.remove }),
    useRestorePoints: () => ({
      data: [
        {
          id: 'rp1',
          status: 'ready',
          created_at: '2026-01-01T00:00:00Z',
          items: [{ kind: 'database', name: 'orders', status: 'ready' }],
        },
      ],
    }),
  }
})

describe('RestorePointsCard', () => {
  it('lists the contents and deletes only after confirming', () => {
    render(<RestorePointsCard projectId="p" projectName="shop" />)
    fireEvent.click(screen.getByRole('button', { name: 'delete' }))
    expect(h.remove).not.toHaveBeenCalled()
    expect(screen.getByText('database orders')).toBeTruthy()
    fireEvent.click(screen.getAllByRole('button', { name: 'delete' }).at(-1)!)
    expect(h.remove).toHaveBeenCalledWith('rp1')
  })
})
