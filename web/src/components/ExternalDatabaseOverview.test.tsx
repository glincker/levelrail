import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { ExternalDatabaseOverview } from './ExternalDatabaseOverview'
import type { ExternalDatabase } from '../types/externalDatabase'

const access = vi.hoisted(() => ({ write: true }))
vi.mock('../hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => access.write }),
}))
vi.mock('./databases/overview/ConnectAppDialog', () => ({
  ConnectAppDialog: ({ database }: { database: string }) => (
    <p>connect {database}</p>
  ),
}))

const db: ExternalDatabase = {
  name: 'billing',
  engine: 'postgres',
  host: 'db.example.com',
  port: 5432,
  tls_mode: 'require',
  has_password: false,
  external: true,
}

function renderOverview() {
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <ExternalDatabaseOverview db={db} />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('ExternalDatabaseOverview next step', () => {
  it('opens the connect app flow for this database', async () => {
    access.write = true
    renderOverview()
    fireEvent.click(
      await screen.findByRole('button', { name: 'Connect an app' }),
    )
    expect(screen.getByText('connect billing')).toBeTruthy()
  })

  it('hides the action without write access', async () => {
    access.write = false
    renderOverview()
    await screen.findByText('db.example.com:5432')
    expect(screen.queryByRole('button', { name: 'Connect an app' })).toBeNull()
  })
})
