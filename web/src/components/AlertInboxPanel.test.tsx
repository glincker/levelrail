import { fireEvent, screen } from '@testing-library/react'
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
let prefs: unknown
const savePrefs = vi.fn()

vi.mock('../queries/inbox', () => ({
  useInbox: () => ({
    isPending: false,
    isError: false,
    data: { pages: [items] },
  }),
  useInboxPrefs: () => ({ data: prefs }),
  useMarkInboxRead: () => ({ mutate: vi.fn(), isPending: false }),
  useSaveInboxPrefs: () => ({ mutate: savePrefs }),
}))
vi.mock('../queries/notificationChannels', () => ({
  useNotificationChannelsOptional: () => ({ data: [] }),
}))
vi.mock('../queries/alertNoise', () => ({
  useCreateSilence: () => ({ mutate: vi.fn() }),
  useSilenceRule: () => ({ mutate: vi.fn(), isPending: false }),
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

  it('names the severity dot so it is not colour only', () => {
    items = [base]
    renderWithQuery(<AlertInboxPanel />)
    expect(screen.getByRole('img', { name: 'Warning' })).toBeTruthy()
  })

  it('puts the target beside the rule name and the event in a badge', () => {
    items = [base]
    renderWithQuery(<AlertInboxPanel />)
    expect(screen.getByText('fired').parentElement?.textContent).toBe(
      'CPU high (web)fired',
    )
  })

  it('round trips the muted apps', () => {
    items = []
    prefs = {
      min_severity: 'warning',
      muted_apps: ['web', 'gone'],
      digest_enabled: false,
      digest_hour: 8,
      digest_channel_id: '',
    }
    renderWithQuery(<AlertInboxPanel />)
    const form = document.querySelector('form') as HTMLFormElement
    fireEvent.submit(form)
    expect(savePrefs).toHaveBeenCalledWith(
      expect.objectContaining({ muted_apps: ['web', 'gone'] }),
      expect.anything(),
    )
    prefs = undefined
  })

  it('links to notification channels when the digest has none to pick', () => {
    items = []
    prefs = {
      min_severity: 'warning',
      muted_apps: [],
      digest_enabled: true,
      digest_hour: 8,
      digest_channel_id: '',
    }
    renderWithQuery(<AlertInboxPanel />)
    expect(
      document.querySelector('a[href="/settings/notification-channels"]'),
    ).toBeTruthy()
    prefs = undefined
  })

  it('offers the rule silence menu, not ack or snooze, on a resolved row', () => {
    items = [{ ...base, rule_id: 'r1', resolved: true }]
    renderWithQuery(<AlertInboxPanel />)
    expect(screen.queryByRole('group')).toBeNull()
    expect(screen.getByRole('button', { name: /silence/i })).toBeTruthy()
  })
})
