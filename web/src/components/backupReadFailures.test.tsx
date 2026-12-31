import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { DatabaseResource } from '../types/databaseDetail'
import { BackupScheduleForm } from './BackupScheduleForm'
import { ComposeDbBackupsCard } from './ComposeDbBackupsCard'
import { DatabaseDataActionsCard } from './databases/DatabaseDataActionsCard'
import { ScheduledDeployCard } from './ScheduledDeployCard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'owner', can: () => true }),
}))

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function renderWithFailing(failing: string, node: React.ReactNode) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string) => {
      if (input.split('?')[0]?.endsWith(failing))
        return Promise.resolve(json({ error: 'store is down' }, 500))
      if (input.endsWith('/schedule'))
        return Promise.resolve(json({ cron: '0 3 * * *', enabled: true }))
      if (input.endsWith('/compose-db-services'))
        return Promise.resolve(
          json([{ service: 'db', engine: 'postgres', scheduled: false }]),
        )
      return Promise.resolve(json([]))
    }),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <AllI18n>{node}</AllI18n>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('a failed read is not an empty list', () => {
  it('shows the scheduled deploy history error', async () => {
    renderWithFailing('/history', <ScheduledDeployCard appName="web" />)
    expect(await screen.findByText(/store is down/)).toBeInTheDocument()
    expect(screen.queryByText(/have run yet/)).toBeNull()
  })

  it('offers no create prompt for compose databases', async () => {
    renderWithFailing('/backup-targets', <ComposeDbBackupsCard appName="web" />)
    expect(await screen.findByText(/store is down/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Connect bucket' })).toBeNull()
  })

  it('states the error on database quick backup', async () => {
    renderWithFailing(
      '/backup-targets',
      <DatabaseDataActionsCard database="orders" />,
    )
    expect(
      await screen.findByText(/Could not load backup targets: .*store is down/),
    ).toBeInTheDocument()
    expect(screen.queryByText(/No backup target yet/)).toBeNull()
  })

  it('shows the error in place of the schedule form', async () => {
    renderWithFailing(
      '/backup-targets',
      <BackupScheduleForm database={{ name: 'orders' } as DatabaseResource} />,
    )
    expect(await screen.findByText(/store is down/)).toBeInTheDocument()
  })
})
