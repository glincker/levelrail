import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import auditLogEn from '../../locales/en/auditLog.json'
import commonEn from '../../locales/en/common.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { auditLogQueryOptions } from '../../queries/auditLog'
import { Route } from './audit-log'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['auditLog', 'common'],
  defaultNS: 'auditLog',
  resources: { en: { auditLog: auditLogEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

const fetchAuditLog = vi.hoisted(() => vi.fn())

vi.mock('@tanstack/react-router', () => {
  const search = {}
  const navigate = () => Promise.resolve()
  return {
    createFileRoute: () => (options: object) => ({
      ...options,
      useSearch: () => search,
      useNavigate: () => navigate,
    }),
    Link: ({ children }: { children: React.ReactNode }) => (
      <a href="/">{children}</a>
    ),
  }
})
vi.mock('../../queries/auditLog', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../queries/auditLog')>()),
  fetchAuditLog,
}))
vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
}))
vi.mock('../../components/AuditAnchorCard', () => ({
  AuditAnchorCard: () => null,
}))
vi.mock('../../components/AuditLogTable', () => ({
  AuditLogTable: ({ entries }: { entries: { id: string }[] }) => (
    <ul>
      {entries.map((e) => (
        <li key={e.id}>{e.id}</li>
      ))}
    </ul>
  ),
}))
vi.mock('../../components/audit/AuditFilterBar', () => ({
  AuditFilterBar: () => null,
}))
vi.mock('../../components/audit/AuditClientChips', () => ({
  AuditClientChips: () => null,
}))
vi.mock('../../components/AgentFilterChips', () => ({
  AgentFilterChips: () => null,
}))

function renderPage() {
  const client = createTestQueryClient()
  client.setQueryData(auditLogQueryOptions().queryKey, [
    { id: 'row-unfiltered' } as never,
  ])
  const Page = (Route as unknown as { component: React.ComponentType })
    .component
  render(
    <QueryClientProvider client={client}>
      <Page />
    </QueryClientProvider>,
  )
}

describe('audit log filter failure', () => {
  it('replaces the rows with an error and retries', async () => {
    fetchAuditLog
      .mockRejectedValueOnce(new Error('filter boom'))
      .mockResolvedValueOnce([{ id: 'row-failed-only' }])
    renderPage()
    expect(screen.getByText('row-unfiltered')).toBeTruthy()

    await userEvent.click(screen.getByRole('button', { name: 'Failed only' }))
    const retry = await screen.findByRole('button', { name: 'Retry' })
    expect(screen.queryByText('row-unfiltered')).toBeNull()

    await userEvent.click(retry)
    expect(await screen.findByText('row-failed-only')).toBeTruthy()
  })
})
