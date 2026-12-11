import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { InboxEntry } from '../../lib/inboxEntries'
import { inboxRowAction } from '../../lib/inboxRowAction'
import { renderWithQuery } from '../../test/renderWithQuery'
import { InboxRowAction } from './InboxRowAction'

const mutate = vi.fn()
let allowed = true

vi.mock('../../queries/deploys', () => ({
  useTriggerDeploy: () => ({ isPending: false, mutate }),
  isPendingApproval: () => false,
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => allowed }),
}))

const entry: InboxEntry = {
  id: 'deploy:1',
  kind: 'deploy',
  severity: 'critical',
  title: 'Deploy of web failed',
  detail: '',
  href: '/apps/web/deploys',
  read: false,
  archived: false,
  deletable: false,
  resolved: false,
  action: {
    type: 'retryDeploy',
    app: 'web',
    image: 'web:2',
    lastGoodImage: 'web:1',
  },
}

describe('inboxRowAction', () => {
  it('picks one action per row', () => {
    expect(inboxRowAction(entry)).toMatchObject({
      image: 'web:1',
      rollback: true,
    })
    expect(inboxRowAction({ ...entry, archived: true })).toBeNull()
    expect(
      inboxRowAction({ ...entry, action: undefined, resolved: true }),
    ).toEqual({ type: 'dismiss' })
    expect(inboxRowAction({ ...entry, action: undefined })).toEqual({
      type: 'link',
      to: '/apps/web/deploys',
      label: 'fix',
    })
  })
})

describe('InboxRowAction redeploy', () => {
  it('deploys the last good image only on the second click', () => {
    allowed = true
    mutate.mockClear()
    renderWithQuery(<InboxRowAction entry={entry} onDismiss={vi.fn()} />)
    const button = screen.getByRole('button')
    fireEvent.click(button)
    expect(mutate).not.toHaveBeenCalled()
    fireEvent.blur(button)
    fireEvent.click(button)
    expect(mutate).not.toHaveBeenCalled()
    fireEvent.click(button)
    expect(mutate).toHaveBeenCalledWith({ image: 'web:1' }, expect.anything())
  })

  it('does nothing without the deploy ability', () => {
    allowed = false
    mutate.mockClear()
    renderWithQuery(<InboxRowAction entry={entry} onDismiss={vi.fn()} />)
    const button = screen.getByRole('button')
    fireEvent.click(button)
    fireEvent.click(button)
    expect(mutate).not.toHaveBeenCalled()
    expect(button).toHaveAttribute('aria-disabled', 'true')
  })
})
