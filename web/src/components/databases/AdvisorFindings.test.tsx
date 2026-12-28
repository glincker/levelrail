import { describe, expect, it, vi, beforeEach } from 'vitest'
import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { QueryClientProvider } from '@tanstack/react-query'
import { createTestQueryClient } from '../../test/testQueryClient'
import { I18nextProvider } from 'react-i18next'
import i18n from '../../i18n'
import { ApiError } from '../../lib/apiError'
import { AdvisorFindings } from './AdvisorFindings'

const advisor = vi.fn()

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    search,
    children,
  }: {
    search?: { sql: string }
    children: ReactNode
  }) => <a href={`?sql=${search?.sql ?? ''}`}>{children}</a>,
}))
vi.mock('../../queries/databases', () => ({
  useDatabase: () => ({ data: { engine: 'postgres' } }),
  databaseKeys: { detail: (n: string) => [n] },
}))
vi.mock('../../queries/databaseAdvisor', async (load) => ({
  ...(await load<typeof import('../../queries/databaseAdvisor')>()),
  useDatabaseAdvisor: () => advisor() as unknown,
}))

const view = () =>
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <AdvisorFindings databaseName="main" />
      </I18nextProvider>
    </QueryClientProvider>,
  )

describe('AdvisorFindings', () => {
  beforeEach(() => advisor.mockReset())

  it('offers connection pooling when slots run out', async () => {
    advisor.mockReturnValue({
      data: {
        findings: [
          {
            id: 'c',
            kind: 'connections_near_limit',
            severity: 'warn',
            title: 'Connections are close to the limit',
          },
        ],
      },
    })
    view()
    expect(
      await screen.findByText('Set up connection pooling'),
    ).toBeInTheDocument()
  })

  it('shows evidence and offers only the statement to the console', async () => {
    advisor.mockReturnValue({
      data: {
        findings: [
          {
            id: 'a',
            kind: 'unused_index',
            severity: 'warn',
            title: 'Index has never been used',
            evidence: { idx_scan: 0 },
            suggestion: 'DROP INDEX CONCURRENTLY "public"."i"; Check first.',
          },
          {
            id: 'b',
            kind: 'long_session',
            severity: 'warn',
            title: 'Session is idle in transaction',
            suggestion:
              'If it must be stopped: SELECT pg_terminate_backend(1);',
          },
        ],
      },
    })
    view()
    expect(await screen.findByText('idx_scan')).toBeInTheDocument()
    const links = screen.getAllByRole('link')
    expect(links).toHaveLength(1)
    expect(links[0]).toHaveAttribute(
      'href',
      '?sql=DROP INDEX CONCURRENTLY "public"."i";',
    )
  })

  it('says so when the caller lacks query access', async () => {
    advisor.mockReturnValue({ error: new ApiError(403, 'forbidden') })
    view()
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'You need query access',
    )
  })
})
