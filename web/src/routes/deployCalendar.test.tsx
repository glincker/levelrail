import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../test/renderWithQuery'

const refetch = vi.fn()

vi.mock('@tanstack/react-router', () => ({
  createFileRoute: () => (options: Record<string, unknown>) => ({ options }),
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('@/queries/deployCalendar', () => ({
  useDeployCalendar: () => ({
    isError: true,
    error: new Error('calendar down'),
    refetch,
  }),
  useCreateCalendarFeed: () => ({
    isError: false,
    error: null,
    isPending: false,
    mutate: vi.fn(),
  }),
}))
vi.mock('../hooks/usePageTitle', () => ({ usePageTitle: vi.fn() }))
vi.mock('../components/shell/PageTemplate', () => ({
  PageTemplate: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
}))
vi.mock('../components/shell/SectionTabGroups', () => ({
  DeploymentsSectionTabs: () => null,
}))
vi.mock('../components/deploy/ScheduleFromCalendarDialog', () => ({
  ScheduleFromCalendarDialog: () => null,
}))

import { Route } from './deploy-calendar'

describe('/deploy-calendar', () => {
  it('offers a retry when the calendar fails to load', () => {
    const Page = Route.options.component as () => React.JSX.Element
    renderWithQueryI18n(<Page />)
    fireEvent.click(screen.getByRole('button', { name: /try again|retry/i }))
    expect(refetch).toHaveBeenCalled()
  })
})
