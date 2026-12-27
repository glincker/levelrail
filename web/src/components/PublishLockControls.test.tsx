import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, renderHook, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { PublishLock } from '../queries/publishLock'
import { PublishLockBanner } from './PublishLockControls'
import { usePublishLockMenuItem } from './usePublishLockMenuItem'

const lockMutate = vi.fn()
const unlockMutate = vi.fn()
const publishMutate = vi.fn()
const state: { data: PublishLock | undefined } = { data: undefined }
const history: { attempts: object[] } = { attempts: [] }

vi.mock('../queries/publishLock', () => ({
  usePublishLock: () => ({ data: state.data }),
  usePublishLockActions: () => ({
    lock: { mutate: lockMutate, isPending: false },
    unlock: { mutate: unlockMutate, isPending: false },
    publish: { mutate: publishMutate, isPending: false, error: null },
  }),
}))
vi.mock('../queries/deployAttempts', () => ({
  deployAttemptsQueryOptions: () => ({
    queryKey: ['attempts'],
    queryFn: () => Promise.resolve(history.attempts),
  }),
}))

function renderBanner() {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <PublishLockBanner appName="web" />
    </QueryClientProvider>,
  )
}
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, opts?: Record<string, unknown>) =>
      typeof opts?.count === 'number' ? `${key}:${opts.count}` : key,
  }),
}))

describe('PublishLockControls', () => {
  beforeEach(() => {
    lockMutate.mockReset()
    unlockMutate.mockReset()
    publishMutate.mockReset()
    history.attempts = []
  })

  it('offers no menu entry while the lock state is unknown', () => {
    state.data = undefined
    const { result } = renderHook(() => usePublishLockMenuItem('web'))
    expect(result.current).toBeNull()
  })

  it('locks an unlocked app from the menu entry', () => {
    state.data = { locked: false, held_builds: [] }
    const { result } = renderHook(() => usePublishLockMenuItem('web'))
    expect(result.current?.label).toBe('publishLock.lock')
    result.current?.onSelect()
    expect(lockMutate).toHaveBeenCalledWith('', expect.anything())
  })

  it('shows who locked it and the held count, and unlocks from the banner', async () => {
    state.data = {
      locked: true,
      locked_by: 'gagan',
      reason: 'launch week',
      held_builds: ['d1', 'd2'],
    }
    renderBanner()
    expect(screen.getByText(/publishLock.bannerBody:2/)).toBeInTheDocument()
    await userEvent.click(
      screen.getByRole('button', { name: 'publishLock.unlock' }),
    )
    expect(unlockMutate).toHaveBeenCalled()
  })

  it('publishes the newest held build', async () => {
    state.data = { locked: true, held_builds: ['d1', 'd2'] }
    history.attempts = [
      { id: 'd3', status: 'failed' },
      { id: 'd2', status: 'succeeded', publish_state: 'held' },
      { id: 'd1', status: 'succeeded', publish_state: 'held' },
    ]
    renderBanner()
    await userEvent.click(
      await screen.findByRole('button', { name: 'publishLock.publishNewest' }),
    )
    expect(publishMutate).toHaveBeenCalledWith('d2')
  })

  it('hides the banner when unlocked', () => {
    state.data = { locked: false, held_builds: ['d1'] }
    const { container } = renderBanner()
    expect(container).toBeEmptyDOMElement()
  })
})
