import { fireEvent, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { InboxEntry } from '../../lib/inboxEntries'
import { renderWithQuery } from '../../test/renderWithQuery'
import { alertScope } from './alertScope'
import { InboxAlertActions } from './InboxAlertActions'

const markMutate = vi.fn()
const silenceMutate = vi.fn()
const toastAdd = vi.fn()
let allowed = true

vi.mock('../../queries/inbox', () => ({
  useMarkInboxRead: () => ({ mutate: markMutate }),
}))
vi.mock('../../queries/alertNoise', () => ({
  useCreateSilence: () => ({ mutate: silenceMutate }),
}))
vi.mock('@/components/ui/toast', () => ({
  toast: { add: (a: unknown): void => void toastAdd(a) },
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => allowed }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
}))

const entry: InboxEntry = {
  id: 'a1',
  kind: 'alert',
  severity: 'critical',
  title: 'CPU high firing',
  detail: '',
  href: '/apps/web/alerts',
  read: false,
  archived: false,
  deletable: true,
  resolved: false,
  groupKey: 'rule-1|web||res|firing',
}

beforeEach(() => {
  allowed = true
  markMutate.mockClear()
  silenceMutate.mockClear()
  toastAdd.mockClear()
})

describe('InboxAlertActions', () => {
  it('parses scope only for firing alerts', () => {
    expect(alertScope(entry)).toEqual({
      ruleId: 'rule-1',
      app: 'web',
      node: '',
    })
    expect(alertScope({ ...entry, resolved: true })).toBeNull()
    expect(alertScope({ ...entry, kind: 'deploy' })).toBeNull()
    expect(alertScope({ ...entry, groupKey: 'rule-1||||firing' })).toBeNull()
    expect(alertScope({ ...entry, groupKey: 'rule-1' })).toBeNull()
  })

  it('acks optimistically and rolls back on error', () => {
    renderWithQuery(<InboxAlertActions entry={entry} />)
    fireEvent.click(screen.getByRole('button', { name: /Ack/ }))
    expect(markMutate).toHaveBeenCalledWith({ ids: ['a1'] }, expect.anything())
    expect(screen.getByRole('button', { name: /Ack/ })).toBeDisabled()
    const opts = markMutate.mock.calls[0]?.[1] as { onError: () => void }
    opts.onError()
    expect(toastAdd).toHaveBeenCalledWith(
      expect.objectContaining({ type: 'error' }),
    )
  })

  it('silences the rule and app for one hour', () => {
    renderWithQuery(<InboxAlertActions entry={entry} />)
    fireEvent.click(screen.getByRole('button', { name: /Silence 1 h/ }))
    expect(silenceMutate).toHaveBeenCalledWith(
      expect.objectContaining({
        matchers: { rule_ids: ['rule-1'], apps: ['web'] },
        duration: '1h',
      }),
      expect.anything(),
    )
  })

  it('blocks silence for a read only caller', () => {
    allowed = false
    renderWithQuery(<InboxAlertActions entry={entry} />)
    fireEvent.click(screen.getByRole('button', { name: /Silence 1 h/ }))
    expect(silenceMutate).not.toHaveBeenCalled()
  })

  it('hides silence but keeps ack when the alert has no app or node', () => {
    renderWithQuery(
      <InboxAlertActions entry={{ ...entry, groupKey: 'rule-1||||firing' }} />,
    )
    expect(screen.queryByRole('button', { name: /Silence 1 h/ })).toBeNull()
    expect(screen.getByRole('button', { name: /Ack/ })).toBeInTheDocument()
  })

  it('blocks ack for a read only caller', () => {
    allowed = false
    renderWithQuery(<InboxAlertActions entry={entry} />)
    fireEvent.click(screen.getByRole('button', { name: /Ack/ }))
    expect(markMutate).not.toHaveBeenCalled()
  })

  it('hides open for an unknown app form', () => {
    renderWithQuery(
      <InboxAlertActions
        entry={{ ...entry, groupKey: 'rule-1|svc:x||r|firing' }}
      />,
    )
    expect(screen.queryByText('Open app')).toBeNull()
  })

  it('opens a database alert on the database route', () => {
    renderWithQuery(
      <InboxAlertActions
        entry={{ ...entry, groupKey: 'rule-1|database:pg||r|firing' }}
      />,
    )
    expect(screen.getByText('Open app')).toBeInTheDocument()
  })
})
