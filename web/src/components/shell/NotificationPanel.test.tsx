import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQuery } from '../../test/renderWithQuery'
import { NotificationPanel } from './NotificationPanel'
import { Popover, PopoverContent } from '@/components/ui/popover'

const markMutate = vi.fn()

vi.mock('../../queries/inbox', () => ({
  useInboxUnreadCount: () => ({ data: 3 }),
  useMarkInboxRead: () => ({ mutate: markMutate, isPending: false }),
}))
vi.mock('../../queries/deviceAuth', () => ({
  useDismissAttentionItem: () => ({ mutate: vi.fn(), isPending: false }),
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
}))

describe('NotificationPanel', () => {
  it('marks every inbox alert read from the bell', () => {
    renderWithQuery(
      <Popover open>
        <PopoverContent>
          <NotificationPanel
            list={[]}
            groups={[]}
            unread={0}
            readIds={[]}
            readSet={new Set()}
            snoozedCount={0}
            showSnoozed={false}
            onToggleSnoozed={() => {}}
            isSnoozed={() => false}
          />
        </PopoverContent>
      </Popover>,
    )
    fireEvent.click(
      screen.getByRole('button', { name: /Alert inbox: Mark all read/ }),
    )
    expect(markMutate).toHaveBeenCalledWith({ all: true })
  })
})
