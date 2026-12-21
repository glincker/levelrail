import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { InboxEntry } from '../../lib/inboxEntries'
import type { DeployAttempt } from '../../types/deployAttempt'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { AlertCauseLine } from './AlertCauseLine'

let attempts: DeployAttempt[] = []
vi.mock('../../queries/deployAttemptsBatch', () => ({
  fetchDeployAttemptsCoalesced: () => Promise.resolve(attempts),
}))

const at = new Date().toISOString()
const entry: InboxEntry = {
  id: 'a1',
  kind: 'alert',
  severity: 'critical',
  title: 't',
  detail: '',
  href: '/alerts',
  read: false,
  archived: false,
  deletable: true,
  resolved: false,
  groupKey: 'r1|web|',
  at,
}
const deploy = (finished: string): DeployAttempt => ({
  id: 'd',
  service_name: 'web',
  image: 'web:1',
  commit_sha: 'abcdef1234',
  status: 'succeeded',
  started_at: finished,
  finished_at: finished,
})

describe('AlertCauseLine', () => {
  it('renders when a deploy finished shortly before', async () => {
    attempts = [deploy(new Date(Date.now() - 10 * 60_000).toISOString())]
    renderWithQueryI18n(<AlertCauseLine entry={entry} />)
    expect(await screen.findByText(/Started after deploy abcdef1/)).toBeTruthy()
  })
  it('renders nothing without a matching deploy', async () => {
    attempts = [deploy(new Date(Date.now() + 10 * 60_000).toISOString())]
    const { container } = renderWithQueryI18n(<AlertCauseLine entry={entry} />)
    await new Promise((r) => setTimeout(r, 20))
    expect(container.textContent).toBe('')
  })
})
