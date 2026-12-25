import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { NoTargetsConfigured } from './BackupsSection'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))

describe('NoTargetsConfigured', () => {
  it('adds a destination in place and keeps the settings link', async () => {
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <NoTargetsConfigured />
        </AllI18n>
      </QueryClientProvider>,
    )
    expect(
      await screen.findByRole('button', { name: 'Connect bucket' }),
    ).toBeInTheDocument()
    expect(screen.getByText('Connect a bucket in Settings')).toBeInTheDocument()
  })
})
