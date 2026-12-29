import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { GrantDialog } from './GrantDialog'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../../queries/databaseAccess', () => ({
  useGrantAccess: () => ({ mutate: vi.fn(), isPending: false, error: null }),
}))

describe('GrantDialog', () => {
  it('names each picker by its label', () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <GrantDialog
          databaseName="db"
          open
          onOpenChange={() => undefined}
          templates={['database-read-only']}
        />
      </QueryClientProvider>,
    )
    for (const name of [
      'grant.principalType',
      'grant.principal',
      'grant.template',
    ]) {
      expect(screen.getByRole('combobox', { name })).toBeInTheDocument()
    }
  })
})
