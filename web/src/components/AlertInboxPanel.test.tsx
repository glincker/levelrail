import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQuery } from '../test/renderWithQuery'
import { AlertInboxPanel } from './AlertInboxPanel'
import type { InboxItem } from '../queries/inbox'

const base: InboxItem = {
  id: 'a1',
  rule_id: 'r1',
  rule_name: 'CPU high',
  event: 'fired',
  severity: 'warning',
  app: 'web',
  read: false,
  at: '2026-12-18T00:00:00Z',
} as InboxItem

let items: InboxItem[] = []

vi.mock('../queries/inbox', () => ({
  useInbox: () => ({
    isPending: false,
    isError: false,
    data: { pages: [items] },
  }),
  useInboxPrefs: () => ({ data: undefined }),
  useMarkInboxRead: () => ({ mutate: vi.fn(), isPending: false }),
  useSaveInboxPrefs: () => ({ mutate: vi.fn() }),
}))
vi.mock('../queries/alertNoise', () => ({
  useCreateSilence: () => ({ mutate: vi.fn() }),
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
}))

describe('AlertInboxPanel row actions', () => {
  it('offers ack and snooze on a firing row', () => {
    items = [base]
    renderWithQuery(<AlertInboxPanel />)
    expect(screen.getAllByRole('button').length).toBeGreaterThan(2)
    expect(screen.getByRole('group')).toBeTruthy()
  })

  it('shows only mark read on a resolved row', () => {
    items = [{ ...base, resolved: true }]
    renderWithQuery(<AlertInboxPanel />)
    expect(screen.queryByRole('group')).toBeNull()
  })
})
