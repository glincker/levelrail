import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { ResumeSqlScheduleAction } from './ResumeSqlScheduleAction'
import type { FixActionProps } from './shared'

function props(params: Record<string, string>): FixActionProps {
  return { item: {}, feed: { params } } as unknown as FixActionProps
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ResumeSqlScheduleAction', () => {
  it('resumes through the schedule resume route', async () => {
    const fetchFn = vi.fn((url: string) => {
      void url
      return Promise.resolve(new Response('{}'))
    })
    vi.stubGlobal('fetch', fetchFn)
    renderWithQueryI18n(
      <ResumeSqlScheduleAction
        {...props({ database: 'shop', schedule_id: 's1', reason: 'access' })}
      />,
    )
    await userEvent.click(await screen.findByRole('button'))
    await waitFor(() => {
      expect(fetchFn.mock.calls[0]?.[0]).toContain('/s1/resume')
    })
  })

  it('offers nothing when the last change is in doubt', () => {
    renderWithQueryI18n(
      <ResumeSqlScheduleAction
        {...props({ database: 'shop', schedule_id: 's1', reason: 'unsure' })}
      />,
    )
    expect(screen.queryByRole('button')).toBeNull()
  })
})
